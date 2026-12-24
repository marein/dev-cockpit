package web

import (
	"encoding/json"
	"errors"
	"path"
	"slices"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/marein/dev-cockpit/internal/assistant"
	"github.com/marein/dev-cockpit/internal/plaintext"
)

var errQuotedFile = errors.New("A quoted file cannot be opened in the Files tab. Remove its quote.")

// maxShownFiles bounds the paths shownFiles keeps per assistant and link.
const maxShownFiles = 1000

// shownFiles holds the files the Files tab showed to senders who may write, by
// assistant and link, the link is empty for the owner. A quote of such a file is
// still sent after the file is gone.
type shownFiles struct {
	mu   sync.Mutex
	sets map[string]map[string][]string
}

func (f *shownFiles) add(id, link, rel string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.sets == nil {
		f.sets = map[string]map[string][]string{}
	}
	if f.sets[id] == nil {
		f.sets[id] = map[string][]string{}
	}
	kept := slices.DeleteFunc(f.sets[id][link], func(known string) bool { return known == rel })
	if len(kept) >= maxShownFiles {
		kept = slices.Delete(kept, 0, len(kept)-maxShownFiles+1)
	}
	f.sets[id][link] = append(kept, rel)
}

func (f *shownFiles) has(id, link, rel string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Contains(f.sets[id][link], rel)
}

func (f *shownFiles) forget(id string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.sets, id)
}

// checkQuotedFiles drops the quotes of files the sender may not quote and reports
// whether it dropped any. link is the guest's link, empty for the owner. It keeps at
// most one quote over the limit, that one makes the service refuse the message.
func (s *Server) checkQuotedFiles(id, link string, quotes []assistant.MessageQuote) (kept []assistant.MessageQuote, refused bool) {
	quotes = quotes[:min(len(quotes), assistant.MaxQuotes+1)]
	kept = make([]assistant.MessageQuote, 0, len(quotes))
	for _, q := range quotes {
		if q.File != "" {
			rel, ok := s.quotableFile(id, link, q.File)
			if !ok {
				refused = true
				continue
			}
			q.File = rel
		}
		kept = append(kept, q)
	}
	return kept, refused
}

// quotableFile answers the clean path of a file the Files tab opens for the sender.
// The path of a missing file passes only if the tab showed the file to the sender,
// a message quotes it or the owner's draft does. Every other path gets the same
// refusal, which tells nothing about the disk.
func (s *Server) quotableFile(id, link, name string) (string, bool) {
	rel, _, _, ok := s.openableFile(id, name)
	if ok {
		return rel, true
	}
	rel, ok = assistant.CleanWorkspaceRel(name)
	if !ok || assistant.IsGenerated(rel) {
		return "", false
	}
	if s.shownFiles.has(id, link, rel) {
		return rel, true
	}
	names := func(q assistant.MessageQuote) bool { return q.File == rel }
	if link == "" {
		if draft, err := s.assistants.Draft(id); err == nil && slices.ContainsFunc(draft.Quotes, names) {
			return rel, true
		}
	}
	inst, err := s.assistants.Get(id)
	return rel, err == nil && slices.ContainsFunc(inst.Messages, func(m assistant.Message) bool { return slices.ContainsFunc(m.Quotes, names) })
}

// fileQuoteSource is the card of a quote of the file at rel as JSON, without a passage.
func fileQuoteSource(rel string, media chatMedia) string {
	out, err := json.Marshal(quoteView(assistant.MessageQuote{File: rel}, "", "", media))
	if err != nil {
		return ""
	}
	return string(out)
}

// quotedFolder is the folder a card shows beside the file name, empty for a file
// directly in assistant-files.
func quotedFolder(rel string) string {
	folder, uploaded := fileFolder(rel)
	if uploaded {
		return path.Join(assistant.UploadDirName, folder)
	}
	return folder
}

// typedText is a user's message as a chat bot posts it. A chat has no quote cards,
// so a message that quotes a file carries the start of each of its quotes and the
// replies as text.
func typedText(m assistant.Message) string {
	if !slices.ContainsFunc(m.Quotes, func(q assistant.MessageQuote) bool { return q.File != "" }) {
		return m.Content
	}
	var parts []string
	for _, q := range m.Quotes {
		head := "Cockpit"
		switch {
		case q.File != "":
			head = "From " + plaintext.Visible(q.File)
		case q.Headline != "":
			head = q.Headline
		case q.Role == assistant.RoleAssistant:
			head = "Assistant"
		case q.Role == assistant.RoleUser:
			head = quoteAuthor(q, "")
		}
		part := head + ":\n> " + strings.ReplaceAll(quoteStart(q.Text), "\n", "\n> ")
		if q.Comment != "" {
			part += "\n" + q.Comment
		}
		parts = append(parts, part)
	}
	if m.Content != "" {
		parts = append(parts, m.Content)
	}
	return strings.Join(parts, "\n\n")
}

// quoteStart cuts a passage at the length where its card folds.
func quoteStart(text string) string {
	if !quoteIsLong(text) {
		return text
	}
	lines := strings.Split(text, "\n")
	text = strings.Join(lines[:min(len(lines), quoteLongLines)], "\n")
	if utf8.RuneCountInString(text) > quoteLongRunes {
		text = string([]rune(text)[:quoteLongRunes])
	}
	return strings.TrimSpace(text) + " …"
}
