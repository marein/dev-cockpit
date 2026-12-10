package assistant

import (
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/marein/dev-cockpit/internal/markdown"
	"github.com/marein/dev-cockpit/internal/statefile"
	"gopkg.in/yaml.v3"
)

// MaxTemplateTitle bounds the title of a message template in characters. The
// title is what a template is found and picked by, one short line on a phone.
const MaxTemplateTitle = 60

// MaxTemplates bounds how many message templates are kept. Each one is
// listed with its whole text wherever a template is picked.
const MaxTemplates = 100

// RecentTemplates is how many of the templates used last a picker offers
// first. The others follow by title, so the list stays one to scan.
const RecentTemplates = 3

// templateFileSlack is what a template file may carry beyond its text, the
// front matter with the title. A bigger file was not written here and is
// left out of the list.
const templateFileSlack = 4 << 10

// The refusals of a message template. The web layer words them, each at the
// field it is about.
var (
	ErrTemplateTitleMissing = errors.New("template title missing")
	ErrTemplateTitleTooLong = errors.New("template title too long")
	ErrTemplateTextMissing  = errors.New("template text missing")
	ErrTemplateTextTooLong  = errors.New("template text too long")
	ErrTemplatesFull        = errors.New("too many templates")
	ErrTemplateUnknown      = errors.New("unknown template")
	ErrTemplateWrite        = errors.New("template not written")
)

// MessageTemplate is a text the user sends again and again, kept once.
// Recent marks one of the templates used last, in the order of a picker.
type MessageTemplate struct {
	Slug   string
	Title  string
	Text   string
	Recent bool
}

// MessageTemplates are shared by every assistant like the memory, but they
// are the user's alone: no turn reads them and nothing of them is written
// into a workspace, so they stand in a directory of their own and never pass
// through Sync. One file per template, the text as it was typed below a
// front matter that holds the title.
//
// When each one was last picked stands beside them, so the order a picker
// offers is the same on every device and travels with them in the backup.
//
//	<state-dir>/assistant/templates/<slug>.md
//	<state-dir>/assistant/templates/used.json
type MessageTemplates struct {
	dir string
	// mu keeps a count and the write it allows together, so two saves
	// cannot both take the last place.
	mu sync.Mutex
}

// NewMessageTemplates is the store of the message templates of a state
// directory.
func NewMessageTemplates(stateDir string) *MessageTemplates {
	return &MessageTemplates{dir: filepath.Join(Root(stateDir), "templates")}
}

// List returns every template, sorted by title.
func (t *MessageTemplates) List() []MessageTemplate {
	files, err := os.ReadDir(t.dir)
	if err != nil {
		return nil
	}
	out := make([]MessageTemplate, 0, len(files))
	for _, f := range files {
		slug, ok := templateSlug(f)
		if !ok {
			continue
		}
		if info, err := f.Info(); err != nil || info.Size() > MaxPromptBytes+templateFileSlack {
			continue
		}
		data, err := os.ReadFile(filepath.Join(t.dir, f.Name()))
		if err != nil {
			continue
		}
		out = append(out, parseTemplate(slug, data))
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := strings.ToLower(out[i].Title), strings.ToLower(out[j].Title)
		if a != b {
			return a < b
		}
		return out[i].Slug < out[j].Slug
	})
	return out
}

// Save writes one template. An empty slug adds a new one under a fresh name,
// so the same title saved twice is two templates; a slug keeps the file it
// names. The text is kept as typed, only the line breaks a form sends as
// CRLF become plain ones.
func (t *MessageTemplates) Save(slug, title, text string) (MessageTemplate, error) {
	title = oneLine(title)
	switch {
	case title == "":
		return MessageTemplate{}, ErrTemplateTitleMissing
	case utf8.RuneCountInString(title) > MaxTemplateTitle:
		return MessageTemplate{}, ErrTemplateTitleTooLong
	}
	text = strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\r", "\n")
	switch {
	case strings.TrimSpace(text) == "":
		return MessageTemplate{}, ErrTemplateTextMissing
	case len(text) > MaxPromptBytes:
		return MessageTemplate{}, ErrTemplateTextTooLong
	}
	if slug != "" && !slugPattern.MatchString(slug) {
		return MessageTemplate{}, ErrTemplateUnknown
	}
	meta, err := yaml.Marshal(entryMeta{Title: title})
	if err != nil {
		return MessageTemplate{}, ErrTemplateWrite
	}
	data := append(append(append([]byte("---\n"), meta...), "---\n"...), text...)

	t.mu.Lock()
	defer t.mu.Unlock()
	if slug == "" || !t.exists(slug) {
		if t.count() >= MaxTemplates {
			return MessageTemplate{}, ErrTemplatesFull
		}
	}
	for slug == "" {
		if fresh := statefile.NewID(); !t.exists(fresh) {
			slug = fresh
		}
	}
	if err := os.MkdirAll(t.dir, 0o700); err != nil {
		return MessageTemplate{}, ErrTemplateWrite
	}
	if err := replace(t.path(slug), data, 0o600); err != nil {
		return MessageTemplate{}, ErrTemplateWrite
	}
	return MessageTemplate{Slug: slug, Title: title, Text: text}, nil
}

// Delete removes one template. One that is gone already is no refusal, the
// list shows what is left.
func (t *MessageTemplates) Delete(slug string) error {
	if !slugPattern.MatchString(slug) {
		return ErrTemplateUnknown
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if err := os.Remove(t.path(slug)); err != nil && !os.IsNotExist(err) {
		return ErrTemplateWrite
	}
	return nil
}

// Picks returns every template in the order a picker offers them: the ones
// used last first, most recent on top, then the others by title.
func (t *MessageTemplates) Picks() []MessageTemplate {
	list := t.List()
	used := map[string]time.Time{}
	statefile.Load(t.usedPath(), &used)
	recent := make([]int, 0, len(list))
	for i, entry := range list {
		if !used[entry.Slug].IsZero() {
			recent = append(recent, i)
		}
	}
	sort.SliceStable(recent, func(a, b int) bool {
		return used[list[recent[a]].Slug].After(used[list[recent[b]].Slug])
	})
	if len(recent) > RecentTemplates {
		recent = recent[:RecentTemplates]
	}
	out := make([]MessageTemplate, 0, len(list))
	first := map[int]bool{}
	for _, i := range recent {
		entry := list[i]
		entry.Recent = true
		out = append(out, entry)
		first[i] = true
	}
	for i, entry := range list {
		if !first[i] {
			out = append(out, entry)
		}
	}
	return out
}

// Use marks a template as picked now. Marks of templates that are gone are
// dropped on the way, so the file never holds more than the templates.
func (t *MessageTemplates) Use(slug string) error {
	if !slugPattern.MatchString(slug) {
		return ErrTemplateUnknown
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if !t.exists(slug) {
		return ErrTemplateUnknown
	}
	used := map[string]time.Time{}
	if err := statefile.Read(t.usedPath(), &used); err != nil {
		return ErrTemplateWrite
	}
	for known := range used {
		if !slugPattern.MatchString(known) || !t.exists(known) {
			delete(used, known)
		}
	}
	used[slug] = time.Now().UTC()
	if err := statefile.Write(t.usedPath(), 0o600, used); err != nil {
		return ErrTemplateWrite
	}
	return nil
}

func (t *MessageTemplates) path(slug string) string { return filepath.Join(t.dir, slug+".md") }

func (t *MessageTemplates) usedPath() string { return filepath.Join(t.dir, "used.json") }

func (t *MessageTemplates) exists(slug string) bool {
	info, err := os.Lstat(t.path(slug))
	return err == nil && info.Mode().IsRegular()
}

func (t *MessageTemplates) count() int {
	files, err := os.ReadDir(t.dir)
	if err != nil {
		return 0
	}
	n := 0
	for _, f := range files {
		if _, ok := templateSlug(f); ok {
			n++
		}
	}
	return n
}

// templateSlug is the slug of a template file: a regular <slug>.md, never a
// link, so nothing the list reads stands outside the directory.
func templateSlug(f os.DirEntry) (string, bool) {
	slug, ok := strings.CutSuffix(f.Name(), ".md")
	return slug, ok && f.Type().IsRegular() && slugPattern.MatchString(slug)
}

// parseTemplate reads a template file back the way Save wrote it: the text
// is everything after the front matter, byte for byte. A file without a
// title is named after its slug.
func parseTemplate(slug string, data []byte) MessageTemplate {
	meta, body := markdown.SplitFrontMatter(data)
	entry := MessageTemplate{Slug: slug, Text: string(body)}
	if len(meta) > 0 {
		var parsed entryMeta
		_ = yaml.Unmarshal(meta, &parsed)
		entry.Title = oneLine(parsed.Title)
	}
	if entry.Title == "" {
		entry.Title = titleFromSlug(slug)
	}
	return entry
}
