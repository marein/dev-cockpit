package render

import "strings"

// AssistantTemplate is one message template in the templates sheet.
type AssistantTemplate struct {
	Slug  string
	Title string
	Text  string
}

// templateStartLines and templateStartRunes bound the start of a template's
// text its row shows, a few lines on a phone.
const (
	templateStartLines = 3
	templateStartRunes = 160
)

// Start is the beginning of the text the row shows, its first lines that
// hold something, cut visibly.
func (t AssistantTemplate) Start() string {
	var lines []string
	cut := false
	for line := range strings.Lines(t.Text) {
		if strings.TrimSpace(line) == "" {
			continue
		}
		if len(lines) == templateStartLines {
			cut = true
			break
		}
		lines = append(lines, strings.TrimRight(line, " \t\n"))
	}
	text := strings.Join(lines, "\n")
	if runes := []rune(text); len(runes) > templateStartRunes {
		text, cut = strings.TrimSpace(string(runes[:templateStartRunes])), true
	}
	if cut {
		text += "…"
	}
	return text
}

// AssistantTemplatesData is the model of the templates sheet's list. Editing
// happens in place, each row carries its own prefilled form.
type AssistantTemplatesData struct {
	Page
	Templates []AssistantTemplate
	MaxTitle  int
	MaxTextKB int
	MaxCount  int
}

// Full says no other template can be added.
func (d AssistantTemplatesData) Full() bool { return len(d.Templates) >= d.MaxCount }
