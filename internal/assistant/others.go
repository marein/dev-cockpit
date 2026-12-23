package assistant

import (
	"slices"
	"strconv"
	"strings"
	"time"
)

// Others is what other people wrote where a message came from, before it.
// Where names the place, a Slack thread say, Left counts the older messages
// the bound left out.
type Others struct {
	Where    string         `json:"where"`
	Left     int            `json:"left,omitempty"`
	Messages []OtherMessage `json:"messages"`
}

// OtherMessage is one message of Others: who wrote it, whether a bot did or
// the user themselves, when, its text and the names of its files.
type OtherMessage struct {
	Name  string    `json:"name"`
	Bot   bool      `json:"bot,omitempty"`
	User  bool      `json:"user,omitempty"`
	At    time.Time `json:"at"`
	Text  string    `json:"text"`
	Files []string  `json:"files,omitempty"`
}

// The bounds of Others. Together with the message itself it has to stay
// within what one process argument takes.
const (
	maxOthersBytes = 24 << 10
	maxOthers      = 200
	maxOtherRunes  = 4000
	maxOtherFiles  = 10
	maxOtherName   = 80
)

// From names where a message came from and who wrote it: the Source by its
// id, like FromSlack, the Place there, like #general or a direct message,
// empty where the source has none, and the Author. Voice says the message
// holds the transcript of what the Author said in a voice message. Link is the
// id of the shared link a guest wrote through: two links can carry one name,
// so it alone says whose message it is, see Message.Through. It reaches no
// page. Skill says the message opens with a skill the assistant's coder lists.
type From struct {
	Source string `json:"source"`
	Place  string `json:"place"`
	Author string `json:"author"`
	Voice  bool   `json:"voice,omitempty"`
	Link   string `json:"link,omitempty"`
	Skill  bool   `json:"skill,omitempty"`
}

// FromSlack, FromTelegram and FromLink are the Source of a message written in
// Slack, in Telegram and through a shared link.
const (
	FromSlack    = "slack"
	FromTelegram = "telegram"
	FromLink     = "link"
)

// MessageSource is a place off the page a message comes from, as the
// cockpit shows it: Label names it in the line the assistant reads and in
// the head the thread shows, Icon is the mark of that head.
type MessageSource struct{ Label, Icon string }

// messageSources are the places off the page a message comes from, by the
// id From keeps. Another place is one entry more.
var messageSources = map[string]MessageSource{
	FromSlack:    {Label: "Slack", Icon: "ti-brand-slack"},
	FromTelegram: {Label: "Telegram", Icon: "ti-brand-telegram"},
	FromLink:     {Label: "a shared link", Icon: "ti-share"},
}

// SourceOf is the place a message came from, for an id this cockpit does not
// know the id itself with a plain mark.
func SourceOf(id string) MessageSource {
	if source, ok := messageSources[id]; ok {
		return source
	}
	return MessageSource{Label: id, Icon: "ti-message"}
}

// Line is where and by whom a message was written, the way its head on the
// page names it.
func (f From) Line() string {
	line := "From " + SourceOf(f.Source).Label
	if f.Place != "" {
		line += ", " + f.Place
	}
	line += ", by " + f.Author
	if f.Voice {
		line += ", transcribed from a voice message"
	}
	return line
}

// PromptWith is Prompt with the files a message brought along, what others
// wrote before it where it came from and where and by whom it was written.
func (s *Service) PromptWith(id, prompt string, from *From, others *Others, attachments []Attachment) (Run, error) {
	text, err := validatePrompt(prompt, len(attachments))
	if err != nil {
		return Run{}, err
	}
	others = fitOthers(others)
	from = fitFrom(from)
	return s.send(id, false, func(Instance) (Message, error) {
		return Message{Content: text, Attachments: attachments, Others: others, From: from}, nil
	})
}

// fitFrom bounds each part of from to one line of a name's length, none
// where it names nobody.
func fitFrom(from *From) *From {
	if from == nil || fitName(from.Author) == "" {
		return nil
	}
	return &From{Source: fitName(from.Source), Place: fitName(from.Place), Author: fitName(from.Author), Voice: from.Voice, Link: from.Link, Skill: from.Skill}
}

// fitName is a name on one line, cut to the length a name may have.
func fitName(name string) string { return truncateRunes(oneLine(name), maxOtherName) }

// fitOthers bounds what others wrote: every name on one line, every text and
// list of files cut, and the newest messages that fit, the older ones
// counted as left out.
func fitOthers(o *Others) *Others {
	if o == nil || (len(o.Messages) == 0 && o.Left <= 0) {
		return nil
	}
	out := &Others{Where: fitName(o.Where), Left: max(o.Left, 0)}
	if out.Where == "" {
		out.Where = "thread"
	}
	size := 0
	for i := len(o.Messages) - 1; i >= 0; i-- {
		m := o.Messages[i]
		said := OtherMessage{Name: fitName(m.Name), Bot: m.Bot, User: m.User, At: m.At.UTC(), Text: truncateRunes(m.Text, maxOtherRunes)}
		if said.Name == "" {
			said.Name = "Somebody"
		}
		for _, file := range m.Files[:min(len(m.Files), maxOtherFiles)] {
			said.Files = append(said.Files, fitName(file))
		}
		size += len(said.Name) + len(said.Text) + len(strings.Join(said.Files, ", ")) + 64
		if size > maxOthersBytes || len(out.Messages) == maxOthers {
			out.Left += i + 1
			break
		}
		out.Messages = append(out.Messages, said)
	}
	slices.Reverse(out.Messages)
	return out
}

// promptOf is the prompt a message of the user becomes: what others wrote
// before it, where and by whom it was written, its words and the files it
// carries.
func promptOf(m Message) string {
	return withOthers(m.Others, withFrom(m.From, withQuotes(m.Quotes, withAttachments(m.Content, m.Attachments))))
}

// withFrom opens the user's message with the cockpit's line of where it was
// written and by whom, the author quoted, so a name never takes the place of
// the cockpit's line. A coder runs a skill only as the first thing it reads, so
// a message that opens with one comes before the line.
func withFrom(from *From, prompt string) string {
	if from == nil {
		return prompt
	}
	line := func(prompt string) string {
		return render("from.md.tmpl", struct {
			Source, Place, Author, Prompt string
			Voice                         bool
		}{SourceOf(from.Source).Label, from.Place, strconv.Quote(from.Author), prompt, from.Voice})
	}
	if _, _, ok := ParseSlashSkill(prompt); ok && from.Skill {
		return strings.TrimRight(prompt, "\n") + "\n\n" + strings.TrimRight(line(""), "\n")
	}
	return line(prompt)
}

type othersData struct {
	Where    string
	Left     int
	Messages []otherData
	Prompt   string
}

type otherData struct {
	At    string
	Name  string
	Role  string
	Lines []string
	Files string
}

var lineBreaks = strings.NewReplacer("\r\n", "\n", "\r", "\n", "\v", "\n", "\f", "\n", "\u0085", "\n", "\u2028", "\n", "\u2029", "\n")

// withOthers puts what others wrote in front of the user's prompt. Every line
// of theirs stands indented under a head line of the cockpit's and every name
// is quoted, so nothing they wrote takes the place of the cockpit's lines or
// of the user's words after them.
func withOthers(o *Others, prompt string) string {
	if o == nil || (len(o.Messages) == 0 && o.Left == 0) {
		return prompt
	}
	data := othersData{Where: o.Where, Left: o.Left, Prompt: prompt}
	for _, m := range o.Messages {
		view := otherData{At: m.At.UTC().Format("2006-01-02 15:04 UTC"), Name: strconv.Quote(m.Name), Lines: strings.Split(lineBreaks.Replace(m.Text), "\n")}
		switch {
		case m.User:
			view.Role = " (the user)"
		case m.Bot:
			view.Role = " (a bot)"
		}
		files := make([]string, len(m.Files))
		for i, file := range m.Files {
			files[i] = strconv.Quote(file)
		}
		view.Files = strings.Join(files, ", ")
		data.Messages = append(data.Messages, view)
	}
	return render("others.md.tmpl", data)
}
