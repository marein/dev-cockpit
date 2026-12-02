package assistant

import (
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// MaxSearchHits bounds what one search across the assistants answers. The
// newest hits come first, so a common word still shows where it was said
// last, and the count says how many more there are.
const MaxSearchHits = 50

// MaxSearchRunes bounds a searched word. Nobody types more into a search
// field, and the word is compared against every message of every thread.
const MaxSearchRunes = 200

const (
	hitRunesBefore = 40
	hitRunesAfter  = 120
)

// Hit is one message that carries a searched word: whose thread it stands
// in, where in that thread, and the words around the first match, the match
// apart so a surface can mark it. Later counts the messages after it, which
// is what tells a reader of the thread's last messages whether it is among
// them.
type Hit struct {
	AssistantID string
	Title       string
	MessageID   string
	Role        Role
	Note        bool
	CreatedAt   time.Time
	Later       int
	Before      string
	Match       string
	After       string
}

// Hits searches every message of every assistant for a word, compared case
// insensitively by Message.carries, the rule `assistant-show --contains`
// narrows a thread by. It answers the newest hits up to MaxSearchHits and how
// many there are in all. An empty word finds nothing. It only reads.
func (s *Service) Hits(word string) ([]Hit, int) {
	word = strings.ToLower(strings.TrimSpace(word))
	if word == "" {
		return nil, 0
	}
	var hits []Hit
	for _, entry := range s.store.List() {
		c, ok := s.store.Load(entry.ID)
		if !ok {
			continue
		}
		for i, m := range c.Messages {
			field, at, ok := m.find(word)
			if !ok {
				continue
			}
			before, match, after := around(field, at, utf8.RuneCountInString(word))
			hits = append(hits, Hit{
				AssistantID: c.ID,
				Title:       c.Title,
				MessageID:   m.ID,
				Role:        m.Role,
				Note:        m.IsNote(),
				CreatedAt:   m.CreatedAt,
				Later:       len(c.Messages) - 1 - i,
				Before:      before,
				Match:       match,
				After:       after,
			})
		}
	}
	sort.SliceStable(hits, func(i, j int) bool { return hits[i].CreatedAt.After(hits[j].CreatedAt) })
	total := len(hits)
	if total > MaxSearchHits {
		hits = hits[:MaxSearchHits]
	}
	return hits, total
}

// around cuts the words around a match out of a field, each piece on one
// line. at and length count runes; the field was searched lowered, which
// keeps every rune where it stood.
func around(field string, at, length int) (string, string, string) {
	runes := []rune(field)
	start := max(at-hitRunesBefore, 0)
	end := min(at+length+hitRunesAfter, len(runes))
	before := oneLineKeepEdges(string(runes[start:at]))
	after := oneLineKeepEdges(string(runes[at+length : end]))
	if start > 0 {
		before = "…" + strings.TrimLeft(before, " ")
	} else {
		before = strings.TrimLeft(before, " ")
	}
	if end < len(runes) {
		after = strings.TrimRight(after, " ") + "…"
	} else {
		after = strings.TrimRight(after, " ")
	}
	return before, oneLineKeepEdges(string(runes[at : at+length])), after
}

// oneLineKeepEdges folds every run of white space to one space and keeps one
// at either end where there was any, so the pieces of a cut join the way the
// text read.
func oneLineKeepEdges(s string) string {
	var b strings.Builder
	space := false
	for _, r := range s {
		if unicode.IsSpace(r) {
			space = true
			continue
		}
		if space {
			b.WriteByte(' ')
			space = false
		}
		b.WriteRune(r)
	}
	if space {
		b.WriteByte(' ')
	}
	return b.String()
}
