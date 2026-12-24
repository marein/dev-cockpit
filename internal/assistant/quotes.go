package assistant

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"
)

const (
	MaxQuotes     = 10
	MaxQuoteRunes = 4000

	maxQuoteBefore = 200
)

// MessageQuote is a passage of a message or, with File set, of the file at that
// path in the workspace. A quote of a file has no message id and no role, so a
// release that does not know File shows its card without a link. Before holds the
// words in front of the passage, a jump finds the right copy of the passage by them.
type MessageQuote struct {
	MessageID   string `json:"messageId"`
	File        string `json:"file,omitempty"`
	Before      string `json:"before,omitempty"`
	Role        Role   `json:"role,omitempty"`
	Author      string `json:"author,omitempty"`
	Headline    string `json:"headline,omitempty"`
	NoteSource  string `json:"noteSource,omitempty"`
	NoteVerdict string `json:"noteVerdict,omitempty"`
	Text        string `json:"text"`
	Comment     string `json:"comment,omitempty"`
	Whole       bool   `json:"whole,omitempty"`
}

var quoteLineEndings = strings.NewReplacer("\r\n", "\n", "\r", "\n")

// Metadata is stamped from c rather than the request so a client cannot spoof
// who spoke. The caller checks the path of a quoted file, it knows which files the
// sender may open.
func resolveQuotes(c Instance, inputs []MessageQuote, strict bool) ([]MessageQuote, error) {
	if len(inputs) == 0 {
		return nil, nil
	}
	if len(inputs) > MaxQuotes {
		if strict {
			return nil, fmt.Errorf("At most %d quotes per message.", MaxQuotes)
		}
		inputs = inputs[:MaxQuotes]
	}
	byID := make(map[string]Message, len(c.Messages))
	for _, m := range c.Messages {
		byID[m.ID] = m
	}
	out := make([]MessageQuote, 0, len(inputs))
	for _, in := range inputs {
		id := strings.TrimSpace(in.MessageID)
		m, ok := byID[id]
		if in.File != "" {
			m, in.Whole = Message{}, false
			in.Before = lastRunes(in.Before, maxQuoteBefore)
		} else if id == "" || !ok {
			if strict {
				return nil, errors.New("A quoted message is no longer in this conversation.")
			}
			continue
		} else {
			in.Before = ""
		}
		text := normalizeQuoteText(in.Text)
		if in.Whole && text == "" {
			text = m.Words()
		}
		if text == "" {
			if strict {
				return nil, errors.New("A quote cannot be empty.")
			}
			continue
		}
		if utf8.RuneCountInString(text) > MaxQuoteRunes {
			if strict {
				return nil, fmt.Errorf("A quote is too long. Keep it under %d characters.", MaxQuoteRunes)
			}
			text = cutQuoteRunes(text, MaxQuoteRunes)
		}
		comment := normalizeQuoteText(in.Comment)
		if len(comment) > MaxPromptBytes {
			if strict {
				return nil, fmt.Errorf("A quote reply is too long. Keep it under %d KB.", MaxPromptBytes/1024)
			}
			comment = cutQuoteBytes(comment, MaxPromptBytes)
		}
		q := MessageQuote{
			MessageID: m.ID,
			File:      in.File,
			Before:    in.Before,
			Role:      m.Role,
			Text:      text,
			Comment:   comment,
			Whole:     in.Whole,
		}
		if m.From != nil {
			if author := oneLine(lineBreaks.Replace(m.From.Author)); author != "" {
				q.Author = author
			}
		}
		if note := quoteNote(m); note != nil {
			q.Headline = oneLine(lineBreaks.Replace(note.Headline))
			q.NoteSource = note.Source
			q.NoteVerdict = note.Verdict
		}
		out = append(out, q)
	}
	if len(out) == 0 {
		return nil, nil
	}
	return out, nil
}

func quoteNote(m Message) *Note {
	if m.Note != nil {
		return m.Note
	}
	return m.Origin
}

func normalizeQuoteText(raw string) string {
	unified := quoteLineEndings.Replace(raw)
	lines := strings.Split(unified, "\n")
	for i, line := range lines {
		lines[i] = strings.TrimRight(line, " \t")
	}
	start := 0
	for start < len(lines) && strings.TrimSpace(lines[start]) == "" {
		start++
	}
	end := len(lines)
	for end > start && strings.TrimSpace(lines[end-1]) == "" {
		end--
	}
	if start == end {
		return ""
	}
	return strings.Join(lines[start:end], "\n")
}

// Words is the message as text: what it says, else the replies to what it
// quotes, else the names of its files, else a note's headline.
func (m Message) Words() string {
	if text := normalizeQuoteText(m.Content); text != "" {
		return text
	}
	var comments []string
	for _, q := range m.Quotes {
		if c := normalizeQuoteText(q.Comment); c != "" {
			comments = append(comments, c)
		}
	}
	if len(comments) > 0 {
		return strings.Join(comments, "\n\n")
	}
	if len(m.Attachments) > 0 {
		names := make([]string, 0, len(m.Attachments))
		for _, a := range m.Attachments {
			if name := oneLine(lineBreaks.Replace(a.Name)); name != "" {
				names = append(names, name)
			}
		}
		if len(names) > 0 {
			return strings.Join(names, ", ")
		}
	}
	if note := quoteNote(m); note != nil {
		return oneLine(lineBreaks.Replace(note.Headline))
	}
	return ""
}

// cutQuoteRunes keeps the result within limit runes so a truncated draft
// quote still passes strict validation on send.
func cutQuoteRunes(s string, limit int) string {
	if utf8.RuneCountInString(s) <= limit {
		return s
	}
	count := 0
	for i := range s {
		if count == limit-1 {
			cut := strings.TrimRight(s[:i], " \t\n")
			if cut != "" {
				return cut + "…"
			}
		}
		if count == limit {
			return s[:i]
		}
		count++
	}
	return s
}

func lastRunes(s string, limit int) string {
	if extra := utf8.RuneCountInString(s) - limit; extra > 0 {
		return string([]rune(s)[extra:])
	}
	return s
}

func cutQuoteBytes(s string, limit int) string {
	if len(s) <= limit {
		return s
	}
	end := 0
	for i := range s {
		if i > limit {
			break
		}
		end = i
	}
	return strings.TrimRight(s[:end], " \t\n")
}

func quotesHaveComment(quotes []MessageQuote) bool {
	for _, q := range quotes {
		if q.Comment != "" {
			return true
		}
	}
	return false
}

type quotesData struct {
	Quotes []quoteData
	Prompt string
	After  bool
}

type quoteData struct {
	Header  string
	Lines   []string
	Comment string
}

// quoteHeader names a file by its path in the workspace, the folder the turn runs
// in. frameHeader in @dc/chat-quote-tray repeats these words to count their bytes.
func quoteHeader(q MessageQuote) string {
	if q.File != "" {
		return "Quoted from the file " + strconv.Quote(q.File) + " in your workspace:"
	}
	if headline := oneLine(lineBreaks.Replace(q.Headline)); headline != "" {
		return "Quoted from Cockpit note " + strconv.Quote(headline) + ":"
	}
	switch q.Role {
	case RoleCockpit:
		return "Quoted from a Cockpit note:"
	case RoleUser:
		if author := oneLine(lineBreaks.Replace(q.Author)); author != "" {
			return "Quoted from " + author + ":"
		}
		return "Quoted from the user's earlier message:"
	case RoleAssistant:
		return "Quoted from your earlier answer:"
	default:
		return "Quoted from an earlier message:"
	}
}

func withQuotes(quotes []MessageQuote, prompt string) string {
	if len(quotes) == 0 {
		return prompt
	}
	_, _, after := ParseSlashSkill(prompt)
	data := quotesData{
		Quotes: make([]quoteData, 0, len(quotes)),
		Prompt: prompt,
		After:  after,
	}
	if after {
		data.Prompt = strings.TrimRight(prompt, "\n")
	}
	for _, q := range quotes {
		data.Quotes = append(data.Quotes, quoteData{
			Header:  quoteHeader(q),
			Lines:   strings.Split(lineBreaks.Replace(q.Text), "\n"),
			Comment: lineBreaks.Replace(q.Comment),
		})
	}
	rendered := render("quotes.md.tmpl", data)
	if after || data.Prompt == "" {
		return strings.TrimRight(rendered, "\n")
	}
	return rendered
}
