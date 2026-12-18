package assistant

import (
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/marein/dev-cockpit/internal/markdown"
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

// Hit is one message or one assistant's name that carries a searched word:
// whose thread it stands in and the words around the first match, the match
// apart so a surface can mark it. A name's hit carries no MessageID and takes
// the time of the thread's last message.
type Hit struct {
	AssistantID string
	Title       string
	MessageID   string
	Role        Role
	Note        bool
	CreatedAt   time.Time
	Before      string
	Match       string
	After       string
}

// Hits searches every assistant's name and every message for a word,
// compared case insensitively by Message.carries, the rule
// `assistant-show --contains` narrows a thread by. A name read as the user's
// own message is cut as written. It answers the newest hits up to
// MaxSearchHits and how many there are in all. An empty word finds nothing. It only reads.
func (s *Service) Hits(word string) ([]Hit, int) {
	word = strings.ToLower(strings.TrimSpace(word))
	if word == "" {
		return nil, 0
	}
	type found struct {
		hit     Hit
		message Message
	}
	var all []found
	for _, entry := range s.store.List() {
		c, ok := s.store.Load(entry.ID)
		if !ok {
			continue
		}
		if name := (Message{Role: RoleUser, Content: c.Title}); name.carries(word) {
			all = append(all, found{message: name, hit: Hit{AssistantID: c.ID, Title: c.Title, CreatedAt: entry.LastMessageAt}})
		}
		for _, m := range c.Messages {
			if !m.carries(word) {
				continue
			}
			all = append(all, found{message: m, hit: Hit{
				AssistantID: c.ID,
				Title:       c.Title,
				MessageID:   m.ID,
				Role:        m.Role,
				Note:        m.IsNote(),
				CreatedAt:   m.CreatedAt,
			}})
		}
	}
	sort.SliceStable(all, func(i, j int) bool { return all[i].hit.CreatedAt.After(all[j].hit.CreatedAt) })
	total := len(all)
	hits := make([]Hit, 0, min(total, MaxSearchHits))
	for _, f := range all[:min(total, MaxSearchHits)] {
		f.hit.Before, f.hit.Match, f.hit.After = snippet(f.message, word)
		hits = append(hits, f.hit)
	}
	return hits, total
}

// snippet cuts the words around the first match. Every body but the user's
// own is Markdown, so its cut is taken from the words it renders to where the
// match survives there, and a reader sees no stars, backticks or link
// addresses around it. The user's message shows as typed.
func snippet(m Message, word string) (string, string, string) {
	field, at, _ := m.find(word)
	if field == m.Content && m.Role != RoleUser {
		plain := markdown.Plain(field)
		lower := strings.ToLower(plain)
		if i := strings.Index(lower, word); i >= 0 {
			field, at = plain, utf8.RuneCountInString(lower[:i])
		}
	}
	return around(field, at, utf8.RuneCountInString(word))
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
