package assistant

import (
	"os"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/marein/dev-cockpit/internal/markdown"
)

// The newest hits are kept, so a common word shows where it was said last.
const MaxSearchHits = 50

// Bounds the work, each word is compared with every message of every
// assistant.
const MaxSearchRunes = 200

const (
	hitRunesBefore = 40
	hitRunesAfter  = 120
)

// The transcripts a search read stay in memory this long after the last
// search. They take hundreds of MiB in a large cockpit, and a search is rare.
const threadsKept = 5 * time.Minute

type Hit struct {
	AssistantID string
	Title       string
	MessageID   string
	Role        Role
	Note        bool
	CreatedAt   time.Time
	Parts       []Part
}

// Part is a piece of a hit's text. Mark is set where a typed word stands.
type Part struct {
	Text string
	Mark bool
}

// Names are not searched, the list filter narrows the assistants by the
// text of their rows.
func (s *Service) Hits(query string) ([]Hit, int) {
	words := strings.Fields(strings.ToLower(query))
	if len(words) == 0 {
		return nil, 0
	}
	type found struct {
		thread  *thread
		message *threadMessage
	}
	newest := make([]found, 0, MaxSearchHits+1)
	total := 0
	for _, t := range s.store.searchable() {
		for i := range t.messages {
			m := &t.messages[i]
			if !holds(m.lower, words) {
				continue
			}
			total++
			// Hits of the same time keep the order of the walk, the index and
			// then the thread.
			at := sort.Search(len(newest), func(i int) bool { return m.createdAt.After(newest[i].message.createdAt) })
			if at == MaxSearchHits {
				continue
			}
			newest = slices.Insert(newest, at, found{t, m})
			newest = newest[:min(len(newest), MaxSearchHits)]
		}
	}
	hits := make([]Hit, 0, len(newest))
	for _, f := range newest {
		hits = append(hits, Hit{
			AssistantID: f.thread.id,
			Title:       f.thread.title,
			MessageID:   f.message.id,
			Role:        f.message.role,
			Note:        f.message.note,
			CreatedAt:   f.message.createdAt,
			Parts:       snippet(f.message, words),
		})
	}
	return hits, total
}

// thread is what the search reads of one transcript.
type thread struct {
	file     os.FileInfo
	id       string
	title    string
	messages []threadMessage
}

type threadMessage struct {
	id        string
	role      Role
	note      bool
	createdAt time.Time
	content   string
	heads     []string
	lower     string
}

func newThread(c Instance, file os.FileInfo) *thread {
	t := &thread{file: file, id: c.ID, title: c.Title, messages: make([]threadMessage, len(c.Messages))}
	for i, m := range c.Messages {
		fields := m.searched()
		t.messages[i] = threadMessage{
			id:        m.ID,
			role:      m.Role,
			note:      m.IsNote(),
			createdAt: m.CreatedAt,
			content:   m.Content,
			heads:     fields[1:],
			lower:     strings.ToLower(strings.Join(fields, "\n")),
		}
	}
	return t
}

// searchable answers a thread for every assistant the index lists, in its
// order. A search within threadsKept of the one before builds only those
// whose transcript was written since. A timer drops them after threadsKept
// without a search, the next search builds each again. A thread whose
// assistant is no longer in the index is dropped, also when another process
// deleted it.
func (s *Store) searchable() []*thread {
	s.keepThreads()
	index := s.List()
	listed := make(map[string]bool, len(index))
	threads := make([]*thread, 0, len(index))
	for _, entry := range index {
		listed[entry.ID] = true
		if t := s.thread(entry.ID); t != nil {
			threads = append(threads, t)
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for id := range s.threads {
		if !listed[id] {
			delete(s.threads, id)
		}
	}
	return threads
}

// keepThreads restarts the time the threads stay. A timer drops them,
// since a sweep on the next search would never free the memory while nobody
// searches. A timer that fired and waits for the lock while a newer search
// starts drops nothing.
func (s *Store) keepThreads() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.searches++
	search := s.searches
	if s.forget != nil {
		s.forget.Stop()
	}
	s.forget = time.AfterFunc(threadsKept, func() { s.forgetThreads(search) })
}

func (s *Store) forgetThreads(search uint64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.searches == search {
		s.threads = nil
	}
}

// thread reads a transcript again only when it changed. Save and Delete drop
// the thread themselves, so a write through this store never depends on the
// file's time. A writer outside it, another process or a restore, replaces
// the file, which the stat tells by inode, size and time. The stat comes
// before the read, so a write in between is read again by the next search.
func (s *Store) thread(id string) *thread {
	if !ValidID(id) {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	file, err := os.Stat(s.transcriptPath(id))
	if err != nil {
		delete(s.threads, id)
		return nil
	}
	if t := s.threads[id]; t != nil && os.SameFile(t.file, file) && t.file.Size() == file.Size() && t.file.ModTime().Equal(file.ModTime()) {
		return t
	}
	c, ok := s.load(id)
	if !ok {
		delete(s.threads, id)
		return nil
	}
	if s.threads == nil {
		s.threads = map[string]*thread{}
	}
	t := newThread(c, file)
	s.threads[id] = t
	return t
}

// holds reports whether every word stands in the lowered text.
func holds(lower string, words []string) bool {
	for _, word := range words {
		if !strings.Contains(lower, word) {
			return false
		}
	}
	return true
}

// A message the user did not type is cut from its rendered text, so no
// stars, backticks or link addresses stand around a mark. When a word stands
// only in the Markdown syntax, the source is cut. A note's headline comes
// before its body.
func snippet(m *threadMessage, words []string) []Part {
	join := func(body string) string { return strings.Join(append(m.heads[:len(m.heads):len(m.heads)], body), "\n") }
	text := join(m.content)
	if m.role != RoleUser {
		if plain := join(markdown.Plain(m.content)); holds(strings.ToLower(plain), words) {
			text = plain
		}
	}
	return excerpt(text, marks(text, words))
}

type span struct{ from, to int }

// marks finds where each word first stands, in runes, and merges spans that
// overlap. ToLower maps rune for rune, so the offsets hold in the text as
// written.
func marks(text string, words []string) []span {
	lower := strings.ToLower(text)
	var spans []span
	for _, word := range words {
		if i := strings.Index(lower, word); i >= 0 {
			from := utf8.RuneCountInString(lower[:i])
			spans = append(spans, span{from, from + utf8.RuneCountInString(word)})
		}
	}
	sort.Slice(spans, func(i, j int) bool { return spans[i].from < spans[j].from })
	var merged []span
	for _, s := range spans {
		if n := len(merged); n > 0 && s.from <= merged[n-1].to {
			merged[n-1].to = max(merged[n-1].to, s.to)
			continue
		}
		merged = append(merged, s)
	}
	return merged
}

// excerpt cuts the text around its marks onto one line. Marks far apart get
// a piece each and the pieces split the length of one, so every mark shows
// and a hit stays about as long as with one mark.
func excerpt(text string, spans []span) []Part {
	runes := []rune(text)
	n := max(len(spans), 1)
	var parts []Part
	put := func(text string, mark bool) {
		if k := len(parts); k > 0 && parts[k-1].Mark == mark {
			parts[k-1].Text += text
			return
		}
		parts = append(parts, Part{Text: text, Mark: mark})
	}
	next, end := 0, 0
	for i, piece := range widen(spans, hitRunesBefore/n, hitRunesAfter/n, len(runes)) {
		switch {
		case i > 0:
			put(" … ", false)
		case piece.from > 0:
			put("…", false)
		}
		space, started := false, false
		for at := piece.from; at < piece.to; at++ {
			if unicode.IsSpace(runes[at]) {
				space = true
				continue
			}
			for next < len(spans) && spans[next].to <= at {
				next++
			}
			if space && started {
				put(" ", false)
			}
			space, started = false, true
			put(string(runes[at]), next < len(spans) && at >= spans[next].from)
		}
		end = piece.to
	}
	if end < len(runes) {
		put("…", false)
	}
	return parts
}

// widen adds before runes ahead of every span and after runes behind it, and
// merges pieces that overlap or touch.
func widen(spans []span, before, after, limit int) []span {
	var pieces []span
	for _, s := range spans {
		piece := span{max(s.from-before, 0), min(s.to+after, limit)}
		if n := len(pieces); n > 0 && piece.from <= pieces[n-1].to {
			pieces[n-1].to = max(pieces[n-1].to, piece.to)
			continue
		}
		pieces = append(pieces, piece)
	}
	return pieces
}
