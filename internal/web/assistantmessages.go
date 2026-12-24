package web

import (
	"cmp"
	"errors"
	"html/template"
	"io"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/marein/dev-cockpit/internal/assistant"
	"github.com/marein/dev-cockpit/internal/coder"
	"github.com/marein/dev-cockpit/internal/filesystem"
	"github.com/marein/dev-cockpit/internal/markdown"
	"github.com/marein/dev-cockpit/internal/web/render"
)

// assistantMessageViews renders the messages from the one at from up to the
// one at to, the part a page shows, each message at its place in the whole
// thread: the messages after a question say whether it was answered. A
// blocked assistant takes no new turn, so it offers no retry and lets no
// waiting message be removed.
func (s *Server) assistantMessageViews(current assistant.Instance, blocked bool, from, to int) []render.AssistantMessageView {
	out := make([]render.AssistantMessageView, 0, to-from)
	answering := s.ownerChoices(current.ID, !blocked)
	pins := s.assistants.Pins(current)
	for i := from; i < to; i++ {
		last := i == len(current.Messages)-1 && !blocked
		view := s.assistantMessageView(current.ID, current.Messages[i], last, !blocked, current.CoderID)
		view.Pin = pinView(current.Messages[i], pins, true)
		answerChoices(&view, current.Messages, i, answering)
		out = append(out, view)
	}
	return out
}

// chatMedia is where the files a rendered message links are served: base is
// the address they hang under, the owner's media route or a guest's shared
// link. linked, when set, collects those files as paths inside the workspace.
// lazy loads them only once they are needed, so a long thread pulls only what
// is read. open returns what the control after a file opens in a new tab,
// without it no such control renders.
type chatMedia struct {
	base   string
	linked map[string]bool
	lazy   bool
	open   func(rel string) string
}

func (m chatMedia) url(rel string) string {
	if m.linked != nil {
		m.linked[rel] = true
	}
	return m.base + escapeMediaPath(rel)
}

func escapeMediaPath(rel string) string {
	parts := strings.Split(rel, "/")
	for i, part := range parts {
		parts[i] = url.PathEscape(part)
	}
	return strings.Join(parts, "/")
}

func ownerMedia(instanceID string) chatMedia {
	return chatMedia{base: "/assistants/" + instanceID + "/media/", lazy: true, open: func(rel string) string {
		return "/assistants/" + instanceID + "/editor?file=" + url.QueryEscape(rel)
	}}
}

func (m chatMedia) fileOpen(rel, target string) markdown.FileOpen {
	if m.open == nil || !showsAsText(rel, target) {
		return markdown.FileOpen{}
	}
	return markdown.FileOpen{Path: rel, URL: m.open(rel)}
}

// assistantMessageView is a message of the owner's chat. Only it carries the
// report a plugin's slot reads, a guest's view is built without.
func (s *Server) assistantMessageView(instanceID string, m assistant.Message, retryable, writable bool, coderID string) render.AssistantMessageView {
	view := s.messageView(instanceID, m, retryable, writable, coderID, "/assistants/"+instanceID, ownerMedia(instanceID))
	view.CanQuote = writable && quotable(m)
	if m.JobReport() {
		view.Report = &render.ChatReportView{Assistant: instanceID, Message: m.ID, Terminal: m.Note.Terminal, Project: m.Note.Project, Verdict: m.Note.Verdict}
	}
	return view
}

// quotable reports whether a message's head offers to quote it whole.
func quotable(m assistant.Message) bool {
	return m.Pinnable() && m.State != assistant.StateQueued && m.Answers == nil
}

func (s *Server) messageView(instanceID string, m assistant.Message, retryable, writable bool, coderID, base string, media chatMedia) render.AssistantMessageView {
	answer := m.Content
	if m.Role != assistant.RoleUser {
		answer = s.workspace.LinkSpaces(instanceID, answer)
	}
	view := render.AssistantMessageView{
		ID:        m.ID,
		RunID:     m.RunID,
		User:      m.Role == assistant.RoleUser,
		Answered:  m.Role == assistant.RoleUser && m.Answers != nil,
		Note:      s.assistantNoteView(m.Note, answer),
		Auto:      m.Auto,
		Origin:    s.assistantNoteView(m.Origin, answer),
		Compact:   compactView(m),
		Author:    render.CoderLabel(coderID),
		Model:     m.Model,
		ModelName: pickDisplayName(m.Model, m.Effort),
		Text:      m.Content,
		State:     string(m.State),
		Error:     m.Error,
		Streaming: m.State == assistant.StateStreaming,
		Failed:    m.State == assistant.StateFailed || m.State == assistant.StateInterrupted,
		// A turn a note bought is never sent again by hand: what bought it
		// was an event, and that event is spent.
		CanRetry:   retryable && m.Role == assistant.RoleAssistant && m.State.Retryable() && !m.Auto,
		Queued:     m.State == assistant.StateQueued,
		Waiting:    writable && m.State == assistant.StateQueued,
		CanDiscard: writable && m.State == assistant.StateQueued,
		Time:       machineTime(m.CreatedAt),
		Quotes:     quoteViews(m.Quotes, coderID, base, media),
	}
	for _, a := range m.Attachments {
		path := s.attachmentPath(instanceID, a)
		width, height := assistantMediaSize(a.Media, path)
		url := ""
		if rel, ok := s.workspaceRel(instanceID, path); ok {
			url = media.url(rel)
		}
		attached := render.AssistantAttachmentView{
			Name:     a.Name,
			URL:      url,
			Media:    a.Media,
			SizeText: filesystem.HumanSize(a.Size),
			Width:    width,
			Height:   height,
			Lazy:     media.lazy,
		}
		if a.Media == "file" {
			if rel, target, ok := s.workspace.ResolveWorkspaceLink(instanceID, path); ok {
				attached.Open = media.fileOpen(rel, target)
			}
			if rel, gone := s.workspace.GoneWorkspaceLink(instanceID, path); gone {
				attached.Gone = rel
			}
		}
		view.Attachments = append(view.Attachments, attached)
	}
	if view.Note != nil || view.Compact != nil {
		view.Author = "Cockpit"
	}
	if view.User && m.From != nil {
		view.From = fromView(*m.From)
	}
	if view.User && m.Picked != nil {
		view.Author = "You"
		view.HTML = plainTextHTML(m.Picked.Note)
		view.Picked = pickedView(m, &view)
	} else if view.User {
		view.Author = "You"
		view.HTML = plainTextHTML(m.Content)
	} else if choices, ok := m.Choices(); ok {
		before, after := s.markdownWithMedia(instanceID, answer, media, choices.Fence)
		view.Parts = []render.ChatPartView{{HTML: before}, {Choices: choicesView(m.ID, choices)}, {HTML: after}}
	} else if m.Content != "" {
		view.HTML, _ = s.markdownWithMedia(instanceID, answer, media, -1)
	}
	// The speaker renders on every message that can be read aloud, a check's
	// report included, and only while text to speech is on; the audio route
	// asks Speakable again for a page from before a settings change.
	if m.Speakable() && !s.voiceTTSOff() {
		view.AudioURL = "/assistants/" + instanceID + "/messages/" + m.ID + "/audio"
	}
	return view
}

// The drawings' pictures show in the card, not again under the message.
func pickedView(m assistant.Message, view *render.AssistantMessageView) *render.ChatPickedView {
	card := &render.ChatPickedView{Picked: *m.Picked, Pictures: map[string]render.AssistantAttachmentView{}, Copy: m.Content, Via: m.Via}
	pictures := m.Picked.Pictures()
	kept := view.Attachments[:0]
	for _, a := range view.Attachments {
		if a.Media == "image" && a.URL != "" && slices.Contains(pictures, a.Name) {
			card.Pictures[a.Name] = a
			continue
		}
		kept = append(kept, a)
	}
	view.Attachments = kept
	return card
}

// attachmentPath is where a message's file sits: in the upload folder of the
// assistant whose message it is, under its own name. The name is what
// identifies the file; the absolute path a transcript stored is where that
// folder stood when the message was sent, and a folder moves, with a restore
// onto another host or with a layout that gave every assistant its own
// workspace.
func (s *Server) attachmentPath(instanceID string, a assistant.Attachment) string {
	dir, err := s.assistants.UploadDir(instanceID)
	if err != nil || a.Name == "" {
		return a.Path
	}
	return filepath.Join(dir, a.Name)
}

// assistantMediaSize is the size a picture or a clip on disk is shown at, and
// nothing at all for every other kind of file: only those reserve a box in the
// transcript, and a size nobody could read is left unsaid.
func assistantMediaSize(media, file string) (int, int) {
	switch media {
	case "image":
		return filesystem.ImageSize(file)
	case "video":
		return filesystem.VideoSize(file)
	}
	return 0, 0
}

// assistantMediaURL turns an absolute path inside one assistant's workspace
// into the URL that serves it. A path outside that workspace yields an empty
// URL, so nothing the coder wrote into the transcript can point the browser
// somewhere else.
//
// The URL carries the assistant, and the path is read inside that assistant's
// workspace: see handleAssistantMedia.
func (s *Server) assistantMediaURL(instanceID, absolute string) string {
	rel, ok := s.workspaceRel(instanceID, absolute)
	if !ok {
		return ""
	}
	return ownerMedia(instanceID).url(rel)
}

// workspaceRel is an absolute path inside one assistant's workspace as the
// path its media addresses carry, and false for a path outside it.
func (s *Server) workspaceRel(instanceID, absolute string) (string, bool) {
	if s.workspace == nil {
		return "", false
	}
	rel, err := filepath.Rel(s.workspace.Dir(instanceID), absolute)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", false
	}
	return filepath.ToSlash(rel), true
}

// markdownWithMedia renders an answer, cut around its top level fenced block
// at cut, which is where the questions it asks stand: what comes before them
// and what after, all of it before for a cut no block holds. A path
// in it is resolved against that assistant's workspace and embedded, so a
// picture, a recording or a clip the assistant points at plays in the answer
// instead of being a dead link. Raw HTML stays disabled in the renderer.
func (s *Server) markdownWithMedia(instanceID, src string, media chatMedia, cut int) (template.HTML, template.HTML) {
	before, after, err := markdown.RenderGFMWithMediaAround(src, func(destination string) (markdown.Media, bool) {
		rel, absolute, ok := s.workspace.ResolveWorkspaceLink(instanceID, destination)
		if !ok {
			gone, ok := s.workspace.GoneWorkspaceLink(instanceID, destination)
			return markdown.Media{URL: media.base + escapeMediaPath(gone), Kind: markdown.KindGone, Open: markdown.FileOpen{Path: gone}}, ok
		}
		kind := assistant.MediaKind(rel)
		width, height := assistantMediaSize(kind, absolute)
		shown := markdown.Media{
			URL:    media.url(rel),
			Kind:   kind,
			Width:  width,
			Height: height,
			Lazy:   media.lazy,
		}
		if kind == "file" {
			shown.Open = media.fileOpen(rel, absolute)
		}
		return shown, true
	}, cut)
	if err != nil {
		return "", ""
	}
	return template.HTML(before), template.HTML(after)
}

// handleAssistantMessage serves one rendered message, pulled by the browser
// when a streamed answer finished. The streamed frames carry no file links,
// the finished message does.
func (s *Server) handleAssistantMessage(c *gin.Context) {
	current, err := s.assistants.Get(c.Param("id"))
	if err != nil {
		c.String(http.StatusNotFound, err.Error())
		return
	}
	wanted := c.Param("messageId")
	blocked := s.assistantBlockedReason(current) != ""
	for i, m := range current.Messages {
		if m.ID != wanted {
			continue
		}
		last := i == len(current.Messages)-1 && !blocked
		views := []render.AssistantMessageView{s.assistantMessageView(current.ID, m, last, !blocked, current.CoderID)}
		views[0].Pin = pinView(m, s.assistants.Pins(current), true)
		answerChoices(&views[0], current.Messages, i, s.ownerChoices(current.ID, !blocked))
		s.linkOwnerChat(views, current.ID)
		c.HTML(http.StatusOK, "assistant_message.gohtml", render.AssistantMessageData{Message: views[0]})
		return
	}
	c.String(http.StatusNotFound, "Message not found.")
}

// assistantWindowSize is how many messages a conversation page renders before
// it starts holding the older ones back. A long conversation is mostly read
// from its end, and rendering a hundred answers turns every visit into a scroll
// through history nobody asked for.
const assistantWindowSize = 20

// assistantBatchSize is how many messages a thread brings at a time as its
// reader moves toward the first or the last one it holds.
const assistantBatchSize = 50

// assistantWindowBound is how many messages a page renders at most from the
// message from names to the thread's end. The thread in the browser holds
// about as many at a time, see BOUND in chat-earlier.js.
const assistantWindowBound = 150

// assistantWindow answers where the page starts and ends its thread and the
// first message of its window. The window is the last messages; a from that
// names an older message starts the thread there, so a pull keeps the
// messages the reader holds above it and a link opens that far back. From a
// message further back than the bound the page holds one batch and not the
// end, the thread brings what comes after as its reader moves down. A from
// the thread does not hold starts at the window.
func assistantWindow(messages []assistant.Message, from string) (int, int, string) {
	if len(messages) == 0 {
		return 0, 0, ""
	}
	start, end := max(0, len(messages)-assistantWindowSize), len(messages)
	window := messages[start].ID
	if at := messageIndex(messages, from); at >= 0 && at < start {
		start = at
		if end-at > assistantWindowBound {
			end = at + assistantBatchSize
		}
	}
	return start, end, window
}

// assistantEarlier names the batch before a thread that starts at start: as
// the fragment the page loads in place, and as the page that shows it, which
// lands on its last message. Before the first message it names no batch and
// counts none, the line it renders waits unseen for a thread that lets go of
// its first messages.
func assistantEarlier(messages []assistant.Message, base string, start int) render.AssistantEarlier {
	if start < 0 || start >= len(messages) {
		return render.AssistantEarlier{}
	}
	earlier := render.AssistantEarlier{Count: start, URL: base + "/messages?before=" + url.QueryEscape(messages[start].ID)}
	if start > 0 {
		earlier.PageURL = base + "?from=" + url.QueryEscape(messages[max(0, start-assistantBatchSize)].ID) + "#message-" + url.PathEscape(messages[start-1].ID)
	}
	return earlier
}

// assistantLater names the batch after a thread that ends before end, the
// way assistantEarlier names the one before it. Its page starts at the first
// message of that batch.
func assistantLater(messages []assistant.Message, base string, end int) render.AssistantLater {
	if end <= 0 || end > len(messages) {
		return render.AssistantLater{}
	}
	later := render.AssistantLater{Count: len(messages) - end, URL: base + "/messages?after=" + url.QueryEscape(messages[end-1].ID)}
	if end < len(messages) {
		later.PageURL = base + "?from=" + url.QueryEscape(messages[end].ID)
	}
	return later
}

// messageIndex is where the message id names stands in the thread, -1 for
// none.
func messageIndex(messages []assistant.Message, id string) int {
	return slices.IndexFunc(messages, func(m assistant.Message) bool { return m.ID == id })
}

// handleAssistantEarlier answers one batch of a thread's messages with the
// lines that name the batch before it and the one after it, see batchSpan.
func (s *Server) handleAssistantEarlier(c *gin.Context) {
	current, err := s.assistants.Get(c.Param("id"))
	if err != nil {
		c.String(http.StatusNotFound, noAssistant)
		return
	}
	start, end, err := batchSpan(current.Messages, c.Request.URL.Query())
	if err != nil {
		c.String(http.StatusNotFound, err.Error())
		return
	}
	views := s.assistantMessageViews(current, s.assistantBlockedReason(current) != "", start, end)
	s.linkOwnerChat(views, current.ID)
	base := "/assistants/" + current.ID
	c.HTML(http.StatusOK, "assistant_earlier_batch.gohtml", batchData(current.Messages, base, start, end, views))
}

// batchData is a batch from start to end with its two lines.
func batchData(messages []assistant.Message, base string, start, end int, views []render.AssistantMessageView) render.AssistantEarlierData {
	return render.AssistantEarlierData{
		Earlier:  assistantEarlier(messages, base, start),
		Later:    assistantLater(messages, base, end),
		Messages: views,
	}
}

var errNoMessage = errors.New("There is no such message.")

// batchSpan is where the batch a request names starts and ends. The thread
// names a message instead of counting, so a message removed meanwhile shifts
// nothing: before is the oldest message a thread holds and asks for the batch
// right before it, after is the last one and asks for the batch right after
// it, from asks for the batch that starts at a message, the way a link to one
// the thread does not hold lands on it, and none of them asks for the last
// batch of the thread. A from the thread does not hold is an address of
// another thread or none, its page stays where it is, so it gets nothing and
// no failure in its console.
func batchSpan(messages []assistant.Message, query url.Values) (int, int, error) {
	if query.Has("before") {
		return earlierSpan(messages, query.Get("before"), query.Get("since"))
	}
	if query.Has("after") {
		at := messageIndex(messages, query.Get("after"))
		if at < 0 {
			return 0, 0, errNoMessage
		}
		return at + 1, min(len(messages), at+1+assistantBatchSize), nil
	}
	if query.Has("from") {
		at := messageIndex(messages, query.Get("from"))
		if at < 0 {
			return 0, 0, nil
		}
		return at, min(len(messages), at+assistantBatchSize), nil
	}
	return max(0, len(messages)-assistantBatchSize), len(messages), nil
}

// earlierSpan is where the batch before the message before names starts and
// ends.
// TODO(v2.0.0): since is how a page up to 1.105.0 asked for everything from
// an older message on, to land on a message above its thread.
func earlierSpan(messages []assistant.Message, before, since string) (int, int, error) {
	end := messageIndex(messages, before)
	if end < 0 {
		return 0, 0, errNoMessage
	}
	start := max(0, end-assistantBatchSize)
	if since != "" {
		start = messageIndex(messages, since)
		if start < 0 || start >= end {
			start = end
		}
	}
	return start, end, nil
}

// handleAssistantMedia serves a file out of one assistant's workspace. It goes
// through http.ServeContent, so a video seeks with range requests instead of
// downloading from the start.
//
// The address carries the assistant, and the path is read inside that
// assistant's own workspace, so one assistant's address serves that assistant's
// files and nobody else's. Reading across stays possible where it belongs, on
// disk, where an assistant reads another's workspace with its own file tools;
// what is scoped here is the browser facing URL.
func (s *Server) handleAssistantMedia(c *gin.Context) {
	id := c.Param("id")
	if _, err := s.assistants.Get(id); err != nil {
		c.String(http.StatusNotFound, err.Error())
		return
	}
	if err := s.serveAssistantMedia(c, id, strings.TrimPrefix(c.Param("path"), "/"), false); err != nil {
		c.String(http.StatusNotFound, err.Error())
	}
}

// serveAssistantMedia serves the file at rel inside an assistant's workspace,
// never cached, as a download when the request asks for one. A guest attaches
// files and has the assistant write some, and they come from the cockpit's own
// origin, so one a browser may read as a page runs no script for the owner
// either. A sandboxed one runs none whatever it is. It answers the error of a
// path that resolves to no file there and writes nothing then.
func (s *Server) serveAssistantMedia(c *gin.Context, id, rel string, sandboxed bool) error {
	target, err := s.workspace.ResolveWorkspaceFile(id, rel)
	if err != nil {
		return err
	}
	file, err := os.Open(target)
	if err != nil {
		return errNoFile
	}
	defer func() { _ = file.Close() }()
	info, err := file.Stat()
	if err != nil {
		return errNoFile
	}
	kind, err := contentType(target, file)
	if err != nil {
		return errNoFile
	}
	c.Header("Content-Type", kind)
	c.Header("Cache-Control", "no-store")
	c.Header("X-Content-Type-Options", "nosniff")
	if sandboxed || !scriptless(kind) {
		c.Header("Content-Security-Policy", "sandbox")
	}
	if c.Query("download") == "1" {
		c.Header("Content-Disposition", cmp.Or(mime.FormatMediaType("attachment", map[string]string{"filename": filepath.Base(target)}), "attachment"))
	}
	// http.ServeFile would redirect an index.html to its folder.
	http.ServeContent(c.Writer, c.Request, "", info.ModTime(), file)
	return nil
}

var errNoFile = errors.New("File not found.")

// contentType is the type a file is served with, by its name and else by what
// it starts with, the way http.ServeContent tells it.
func contentType(name string, file io.ReadSeeker) (string, error) {
	if kind := mime.TypeByExtension(filepath.Ext(name)); kind != "" {
		return kind, nil
	}
	head, err := io.ReadAll(io.LimitReader(file, 512))
	if err != nil {
		return "", err
	}
	_, err = file.Seek(0, io.SeekStart)
	return http.DetectContentType(head), err
}

// scriptless reports a type no browser runs a script of the page's origin
// from. Only these are named, any other counts as one that may.
func scriptless(contentType string) bool {
	kind, _, err := mime.ParseMediaType(contentType)
	if err != nil || strings.HasSuffix(kind, "xml") {
		return false
	}
	top, _, _ := strings.Cut(kind, "/")
	return top == "image" || top == "video" || top == "audio" || kind == "text/plain" || kind == "application/pdf"
}

// linkOwnerChat links the owner's bubbles of an assistant's chat: the files of
// every project its absolute paths name, and the coders of its jobs.
func (s *Server) linkOwnerChat(views []render.AssistantMessageView, owner string) {
	linkChatViews(views, s.assistantPathLinker(owner, ownerMedia(owner)).linkedText)
	linkChatViews(views, newCoderLinker(s.runningJobCoders(owner), "").linkedText)
}

// runningJobCoders answers the coders of an assistant's jobs that run right
// now, each once, in the order of its jobs.
func (s *Server) runningJobCoders(owner string) []string {
	jobs := s.watcher.ListOf(owner)
	if len(jobs) == 0 {
		return nil
	}
	running := s.terminalSessions()
	var out []string
	for _, job := range jobs {
		if ref, ok := running[job.Terminal]; ok && ref.Kind == "coder" && !slices.Contains(out, job.Terminal) {
			out = append(out, job.Terminal)
		}
	}
	return out
}

// coderLinker links the coders an assistant's chat names to their pages
// under base. The chat names a coder by the id the cockpit printed for it,
// whole or as its short id, so a word that is one of them is the mention. A
// short id two coders share names neither.
type coderLinker struct{ hrefs map[string]string }

// newCoderLinker answers the linker of the coders ids names.
func newCoderLinker(ids []string, base string) coderLinker {
	l := coderLinker{hrefs: map[string]string{}}
	shared := map[string]bool{}
	for _, id := range ids {
		href := base + "/coders/" + url.PathEscape(id)
		l.hrefs[id] = href
		short := coder.ShortID(id)
		if other, ok := l.hrefs[short]; ok && other != href {
			shared[short] = true
		}
		l.hrefs[short] = href
	}
	for short := range shared {
		delete(l.hrefs, short)
	}
	return l
}

// linkedText escapes text with an anchor around every mention of a coder.
func (l coderLinker) linkedText(text string) string {
	var b strings.Builder
	at := 0
	if len(l.hrefs) > 0 {
		for start, token := range filesystem.Tokens(text) {
			word := strings.TrimRight(token, ".,:;!?")
			href, ok := l.hrefs[word]
			if !ok {
				continue
			}
			b.WriteString(template.HTMLEscapeString(text[at:start]))
			b.WriteString(`<a href="` + template.HTMLEscapeString(href) + `">` + template.HTMLEscapeString(word) + "</a>")
			at = start + len(word)
		}
	}
	b.WriteString(template.HTMLEscapeString(text[at:]))
	return b.String()
}

// fromView is the head of a message written off the page, in the words its
// prompt line has.
func fromView(from assistant.From) *render.ChatFromView {
	source := assistant.SourceOf(from.Source)
	return &render.ChatFromView{Label: source.Label, Place: from.Place, Author: from.Author, Line: from.Line(), Icon: source.Icon, Voice: from.Voice}
}
