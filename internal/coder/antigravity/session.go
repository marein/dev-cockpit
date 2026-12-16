package antigravity

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/marein/dev-cockpit/internal/coder"
	"github.com/marein/dev-cockpit/internal/filesystem"
	"github.com/marein/dev-cockpit/internal/proctree"
)

// A conversation is one SQLite database, conversations/<id>.db, which is
// what `agy conversations list` lists. agy writes it with the first message,
// or with a /rename before it, together with a row in its index beside it,
// conversation_summaries.db: the title, a preview, the workspace as
// workspace_uris (["file:///path"]) and parent_conversation_id, set for a
// subagent's conversation, status, CASCADE_RUN_STATUS_RUNNING while a turn
// runs or waits on an approval and CASCADE_RUN_STATUS_IDLE once it is over,
// also after a cancel the transcript has no step for, and not_fully_idle, set
// while a turn runs and, once it is over, while work it left in the
// background runs. A daemon, a killed subagent and a command killed from
// outside leave it clear, and a fresh start of agy resets it (all verified
// on 1.5.30). The index is read strictly read only, see coder.SQLiteQuery.
// Where it has no row, cache/last_conversations.json, which maps a workspace
// to its newest conversation for `agy -c`, names the workspace.

const (
	conversationsDir = "conversations"
	brainDir         = "brain"
	presenceDir      = "presence"
	summariesFile    = "conversation_summaries.db"
	lastFile         = "cache/last_conversations.json"
	uploadsDir       = "dev-cockpit-files"
	lastFileLimit    = 4 << 20
	cliTimeout       = 30 * time.Second
	cliOutputLimit   = 64 << 10
	deleteSettle     = 5 * time.Second
	deletePoll       = 250 * time.Millisecond
)

const summariesQuery = `SELECT conversation_id, title, preview, workspace_uris, parent_conversation_id, status, not_fully_idle != 0 AS pending FROM conversation_summaries`

const runIdle = "CASCADE_RUN_STATUS_IDLE"

var (
	conversationIDPattern   = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
	conversationFilePattern = regexp.MustCompile(`^([0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12})\.db(-wal|-shm)?$`)
	presencePattern         = regexp.MustCompile(`^([0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12})\.lock$`)
)

type summaryRow struct {
	ID            string `json:"conversation_id"`
	Title         string `json:"title"`
	Preview       string `json:"preview"`
	WorkspaceURIs string `json:"workspace_uris"`
	Parent        string `json:"parent_conversation_id"`
	Status        string `json:"status"`
	Pending       int    `json:"pending"`
}

type summary struct {
	name      string
	workspace string
	subagent  bool
	idle      bool
	pending   bool
}

type sessionRepository struct {
	root string
	// assistant holds the conversations of assistants, which the repository
	// lists under the id the assistant chose, see assistantSessions.
	assistant *assistantSessions
	query     func(sql string) ([]byte, error)
	remove    func(id string) error
	sleep     func(time.Duration)
	now       func() time.Time

	mu             sync.Mutex
	summaries      map[string]summary
	summariesStamp string
	last           map[string]string
	lastStamp      string
}

func newSessionRepository(root string, assistant *assistantSessions) *sessionRepository {
	return &sessionRepository{
		root:      root,
		assistant: assistant,
		query:     coder.SQLiteQuery(filepath.Join(root, summariesFile)),
		remove:    cleanConversation,
		sleep:     time.Sleep,
		now:       time.Now,
	}
}

// cleanConversation deletes through agy's own command, which takes the
// conversation's database and its index row along but leaves brain/<id>/
// behind (verified on 1.5.30, agy issue #1984).
func cleanConversation(id string) error {
	ctx, cancel := context.WithTimeout(context.Background(), cliTimeout)
	defer cancel()
	_, err := coder.RunListCommand(ctx, cliOutputLimit, "agy", "conversations", "clean", "--yes", id)
	return err
}

func (r *sessionRepository) List() []coder.Session {
	entries, err := os.ReadDir(filepath.Join(r.root, conversationsDir))
	if err != nil {
		return nil
	}
	updated := map[string]time.Time{}
	for _, entry := range entries {
		match := conversationFilePattern.FindStringSubmatch(entry.Name())
		if match == nil {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			continue
		}
		if info.ModTime().After(updated[match[1]]) {
			updated[match[1]] = info.ModTime().UTC()
		}
	}
	summaries := r.readSummaries()
	last := r.readLast()
	assistants := r.assistant.byNative()
	out := make([]coder.Session, 0, len(updated))
	for id, at := range updated {
		if !r.hasDatabase(id) {
			continue
		}
		s := summaries[id]
		if s.subagent {
			continue
		}
		workspace := s.workspace
		if workspace == "" {
			workspace = last[id]
		}
		if workspace == "" {
			continue
		}
		if info, err := os.Stat(workspace); err != nil || !info.IsDir() {
			continue
		}
		address, name := id, s.name
		if own, ok := assistants[id]; ok {
			address, name = own.id, own.name
		}
		out = append(out, coder.Session{
			SessionID: address,
			Name:      coder.DisplayName(name, address),
			CWD:       workspace,
			UpdatedAt: at,
		})
	}
	sort.SliceStable(out, func(i, j int) bool { return coder.LessSession(out[i], out[j]) })
	return out
}

// nativeID maps the id an assistant chose for its session onto the
// conversation agy minted for it. Every other id is agy's own and comes back
// unchanged.
func (r *sessionRepository) nativeID(sessionID string) string {
	id := strings.TrimSpace(sessionID)
	if entry, ok := r.assistant.session(id); ok && entry.Native != "" {
		return entry.Native
	}
	return id
}

func (r *sessionRepository) lastModel(sessionID string) string {
	if r == nil || r.root == "" {
		return ""
	}
	return lastModel(r.root, r.nativeID(sessionID))
}

// assistantExists answers whether agy still holds the conversation of an
// assistant's session.
func (r *sessionRepository) assistantExists(sessionID string) bool {
	entry, ok := r.assistant.session(sessionID)
	if !ok || entry.Native == "" {
		return false
	}
	id, err := validSessionID(entry.Native)
	return err == nil && r.hasDatabase(id)
}

func (r *sessionRepository) hasDatabase(id string) bool {
	info, err := os.Stat(filepath.Join(r.root, conversationsDir, id+".db"))
	return err == nil && info.Mode().IsRegular()
}

// readSummaries reads agy's index, again only once its files moved. A failed
// reading keeps what was read before: the index is a help for names and
// workspaces, never the list of what exists.
func (r *sessionRepository) readSummaries() map[string]summary {
	stamp, ok := fileStamp(filepath.Join(r.root, summariesFile))
	if !ok {
		return nil
	}
	if wal, ok := fileStamp(filepath.Join(r.root, summariesFile+"-wal")); ok {
		stamp += "/" + wal
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if stamp == r.summariesStamp {
		return r.summaries
	}
	out, err := r.query(summariesQuery)
	if err != nil {
		return r.summaries
	}
	var rows []summaryRow
	if err := json.Unmarshal(out, &rows); err != nil {
		return r.summaries
	}
	summaries := make(map[string]summary, len(rows))
	for _, row := range rows {
		id := strings.TrimSpace(row.ID)
		if !conversationIDPattern.MatchString(id) {
			continue
		}
		name := strings.Join(strings.Fields(row.Title), " ")
		if name == "" {
			name = coder.ShortTitle(row.Preview)
		}
		summaries[id] = summary{
			name:      name,
			workspace: firstWorkspace(row.WorkspaceURIs),
			subagent:  strings.TrimSpace(row.Parent) != "",
			idle:      strings.TrimSpace(row.Status) == runIdle,
			pending:   row.Pending != 0,
		}
	}
	r.summaries, r.summariesStamp = summaries, stamp
	return summaries
}

// firstWorkspace reads the folder a conversation was started in out of the
// index's workspace_uris, a JSON list of file URIs. A plain path is taken as
// well, and anything that is no absolute local path is no workspace.
func firstWorkspace(raw string) string {
	raw = strings.TrimSpace(raw)
	var uris []string
	if err := json.Unmarshal([]byte(raw), &uris); err != nil {
		uris = []string{raw}
	}
	for _, uri := range uris {
		if path := localPath(uri); path != "" {
			return coder.NormalizeCWD(path)
		}
	}
	return ""
}

func localPath(uri string) string {
	uri = strings.TrimSpace(uri)
	if strings.HasPrefix(uri, "file://") {
		parsed, err := url.Parse(uri)
		if err != nil || (parsed.Host != "" && parsed.Host != "localhost") {
			return ""
		}
		uri = parsed.Path
	}
	if !filepath.IsAbs(uri) {
		return ""
	}
	return filepath.Clean(uri)
}

// readLast inverts cache/last_conversations.json into conversation id to
// workspace.
func (r *sessionRepository) readLast() map[string]string {
	path := filepath.Join(r.root, lastFile)
	stamp, ok := fileStamp(path)
	if !ok {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if stamp == r.lastStamp {
		return r.last
	}
	f, err := os.Open(path)
	if err != nil {
		return r.last
	}
	defer f.Close()
	var byWorkspace map[string]string
	if err := json.NewDecoder(io.LimitReader(f, lastFileLimit)).Decode(&byWorkspace); err != nil {
		return r.last
	}
	last := make(map[string]string, len(byWorkspace))
	for workspace, id := range byWorkspace {
		if path := localPath(workspace); path != "" && conversationIDPattern.MatchString(id) {
			last[id] = coder.NormalizeCWD(path)
		}
	}
	r.last, r.lastStamp = last, stamp
	return last
}

func fileStamp(path string) (string, bool) {
	info, err := os.Stat(path)
	if err != nil {
		return "", false
	}
	return fmt.Sprintf("%d:%d", info.ModTime().UnixNano(), info.Size()), true
}

// ProcessSession implements coder.LateSessionRecords: an agy process keeps
// presence/<id>.lock open and locked for every conversation it has open, for
// as long as it has it open. The conversation's own database is closed
// between turns (both verified on 1.5.30). A subagent's conversation belongs
// to its parent and ties no pane.
func (r *sessionRepository) ProcessSession(pid int) (string, bool) {
	root := filepath.Join(coder.NormalizeCWD(r.root), presenceDir)
	summaries := r.readSummaries()
	for _, p := range proctree.Capture().Descendants(pid) {
		for _, path := range proctree.OpenFiles(p) {
			if filepath.Dir(path) != root {
				continue
			}
			match := presencePattern.FindStringSubmatch(filepath.Base(path))
			if match == nil || summaries[match[1]].subagent {
				continue
			}
			return match[1], true
		}
	}
	return "", false
}

// SwitchesSessions implements coder.SwitchingSessionRecords: /clear closes
// the conversation's lock and opens the new one's, whose database and index
// row agy writes at once, and /resume opens one it had before. The process
// holds the lock of one main conversation at a time (all verified on
// 1.5.30). A coder started with a task or resumed has a pane named after the
// conversation it began with.
func (r *sessionRepository) SwitchesSessions() bool { return true }

// DeleteSession removes the conversation through agy, then what agy leaves:
// its brain folder and the uploads the cockpit kept for it. agy skips a
// conversation an agy still has open, and one whose session was just stopped
// is let go about half a second later (verified on 1.5.30), so the clean is
// tried again for a few seconds. A database still standing then ends the
// delete before anything of it is touched.
func (r *sessionRepository) DeleteSession(sessionID string) error {
	if err := r.deleteConversation(r.nativeID(sessionID)); err != nil {
		return err
	}
	if err := r.assistant.forget(strings.TrimSpace(sessionID)); err != nil {
		log.Printf("antigravity: the deleted conversation of session %s stays written down: %v", sessionID, err)
	}
	return nil
}

func (r *sessionRepository) deleteConversation(sessionID string) error {
	id, err := validSessionID(sessionID)
	if err != nil {
		return err
	}
	cleanErr := r.remove(id)
	for waited := time.Duration(0); r.hasDatabase(id) && waited < deleteSettle; waited += deletePoll {
		r.sleep(deletePoll)
		cleanErr = r.remove(id)
	}
	if r.hasDatabase(id) {
		if cleanErr != nil {
			return fmt.Errorf("agy kept the conversation: %w", cleanErr)
		}
		return errors.New("agy kept the conversation, it is open in another agy.")
	}
	if err := os.RemoveAll(filepath.Join(r.root, brainDir, id)); err != nil {
		return err
	}
	if dir, err := r.uploadDir(id); err == nil {
		_ = os.RemoveAll(dir)
	}
	return nil
}

// ListFiles answers no files for a session agy has not written yet.
func (r *sessionRepository) ListFiles(sessionID string) ([]filesystem.File, error) {
	dir, err := r.filesDir(sessionID)
	if errors.Is(err, coder.ErrNoSessionFiles) {
		return []filesystem.File{}, nil
	}
	if err != nil {
		return nil, err
	}
	return filesystem.ListFiles(dir)
}

func (r *sessionRepository) SaveFile(sessionID, rawName string, src io.Reader) (filesystem.File, error) {
	dir, err := r.filesDir(sessionID)
	if err != nil {
		return filesystem.File{}, err
	}
	return filesystem.SaveFile(dir, rawName, src)
}

func (r *sessionRepository) OpenFile(sessionID, rawName string) (filesystem.OpenedFile, error) {
	dir, err := r.filesDir(sessionID)
	if err != nil {
		return filesystem.OpenedFile{}, err
	}
	return filesystem.OpenFile(dir, rawName)
}

func (r *sessionRepository) DeleteFile(sessionID, rawName string) (filesystem.File, error) {
	dir, err := r.filesDir(sessionID)
	if err != nil {
		return filesystem.File{}, err
	}
	return filesystem.DeleteFile(dir, rawName)
}

// filesDir is where the cockpit keeps the uploads of a conversation agy has
// written. Before that a coder runs under the key the cockpit minted, and a
// file kept under it would be lost once agy writes the conversation under an
// id of its own.
func (r *sessionRepository) filesDir(sessionID string) (string, error) {
	dir, err := r.uploadDir(sessionID)
	if err != nil {
		return "", err
	}
	id, _ := validSessionID(sessionID)
	if !r.hasDatabase(id) {
		return "", coder.ErrNoSessionFiles
	}
	return dir, nil
}

func (r *sessionRepository) uploadDir(sessionID string) (string, error) {
	id, err := validSessionID(sessionID)
	if err != nil {
		return "", err
	}
	return filepath.Abs(filepath.Join(r.root, uploadsDir, id))
}

func validSessionID(raw string) (string, error) {
	id := strings.TrimSpace(raw)
	if id == "" {
		return "", errors.New("Session identifier is required.")
	}
	if !conversationIDPattern.MatchString(id) {
		return "", errors.New("Invalid session identifier.")
	}
	return id, nil
}
