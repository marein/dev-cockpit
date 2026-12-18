package assistant

import (
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/marein/dev-cockpit/internal/markdown"
)

// Newest first, so a common word still shows where it was said last.
const MaxSearchHits = 50

// The word is compared against every message of every thread.
const MaxSearchRunes = 200

const (
	hitRunesBefore = 40
	hitRunesAfter  = 120
)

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

func (s *Service) Hits(word string) ([]Hit, int) {
	word = strings.ToLower(strings.TrimSpace(word))
	if word == "" {
		return nil, 0
	}
	type found struct {
		hit     Hit
		message Message
		nameAt  int
	}
	var all []found
	for _, entry := range s.store.List() {
		c, ok := s.store.Load(entry.ID)
		if !ok {
			continue
		}
		// A name has no time of its own, it sorts where its thread last spoke.
		lower := strings.ToLower(c.Title)
		if i := strings.Index(lower, word); i >= 0 {
			all = append(all, found{nameAt: utf8.RuneCountInString(lower[:i]), hit: Hit{AssistantID: c.ID, Title: c.Title, CreatedAt: entry.LastMessageAt}})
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
		if f.hit.MessageID == "" {
			f.hit.Before, f.hit.Match, f.hit.After = around(f.hit.Title, f.nameAt, utf8.RuneCountInString(word))
		} else {
			f.hit.Before, f.hit.Match, f.hit.After = snippet(f.message, word)
		}
		hits = append(hits, f.hit)
	}
	return hits, total
}

// Cut from the rendered words, so no stars, backticks or link addresses stand around the match.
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
