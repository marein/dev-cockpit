package render

import "html/template"

// The limits of the Files tab, /docs names them.
const (
	// FilesMost is the number of files the list holds.
	FilesMost = 10000
	// MaxFileShown is the size up to which the tab shows a text.
	MaxFileShown = 2 << 20
)

// AssistantFile is what the head of an open file says. Folder is empty for a file
// directly in assistant-files or user-upload, Uploaded marks one from
// user-upload.
type AssistantFile struct {
	Path     string
	Name     string
	Stamp    string
	Folder   string
	Uploaded bool
	Size     string
	Modified string
	Raw      string
}

// NameHead and NameTail split the name, so a narrow head still shows its end.
func (f AssistantFile) NameHead() string { head, _ := splitName(f.Name); return head }
func (f AssistantFile) NameTail() string { _, tail := splitName(f.Name); return tail }

const nameTail = 9

func splitName(name string) (string, string) {
	runes := []rune(name)
	if len(runes) <= 2*nameTail {
		return name, ""
	}
	return string(runes[:len(runes)-nameTail]), string(runes[len(runes)-nameTail:])
}

// AssistantFileView is one file opened in place of the list. Shows is image,
// video, audio, pdf, markdown, html or text, or empty for the facts alone, Why
// then holds the reason if there is one to name. Owner is the assistant's name
// in the question for the trust. An edit starts from Text and Version.
// WriteURL is where the writes go, empty for a guest who only reads, EditorURL
// opens the file in the editor, empty for every guest. Quote is the card of a
// quote of the file as JSON, empty when the reader cannot quote the file.
type AssistantFileView struct {
	Page
	File      AssistantFile
	Shows     string
	Owner     string
	HTML      template.HTML
	Text      string
	Version   string
	CanEdit   bool
	Why       string
	Width     int
	Height    int
	WriteURL  string
	EditorURL string
	Quote     string
}
