package web

import (
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/marein/dev-cockpit/internal/assistant"
	"github.com/marein/dev-cockpit/internal/markdown"
	"github.com/marein/dev-cockpit/internal/web/render"
)

func TestAThreadOffersToOpenWhatTheFilesTabShows(t *testing.T) {
	s, id, _, _ := workspaceLinkServer(t)
	root := s.workspace.Dir(id)
	writeFiles(t, root, "assistant-files/plan.md", "assistant-files/page.html", "assistant-files/paper.pdf", "assistant-files/pic.svg")
	for name, body := range map[string]string{
		"pack.zip":  "PK\x03\x04\x00\x00",
		"empty.txt": "",
		"large.log": strings.Repeat("a", render.MaxFileShown+1),
		"full.log":  strings.Repeat("a", render.MaxFileShown),
	} {
		if err := os.WriteFile(root+"/assistant-files/"+name, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for _, media := range []chatMedia{ownerMedia(id), guestMedia("/share/t/assistants/" + id)} {
		for name, opens := range map[string]bool{
			"assistant-files/plan.md": true, "assistant-files/page.html": true, "assistant-files/empty.txt": true, "assistant-files/full.log": true,
			"assistant-files/pack.zip": false, "assistant-files/large.log": false, "assistant-files/paper.pdf": false, "assistant-files/pic.svg": false,
			"shot.png": false, "clip.mp4": false, "voice.mp3": false,
		} {
			html, _ := s.markdownWithMedia(id, "[it]("+name+")", media, -1)
			control := `data-chat-file-open="` + name + `"`
			if strings.Contains(string(html), control) != opens || strings.Contains(string(html), assistantGone) {
				t.Errorf("%s: opens %v, got %s", name, opens, html)
			}
		}
	}
	guest, _ := s.markdownWithMedia(id, "[it](assistant-files/plan.md)", guestMedia("/share/t/assistants/"+id), -1)
	if strings.Contains(string(guest), `href="/assistants/`) || !strings.Contains(string(guest), `href="/share/t/assistants/`+id+`/files/raw/assistant-files/plan.md"`) {
		t.Errorf("a guest's control leads out of the link: %s", guest)
	}
}

const assistantGone = "data-chat-file-gone"

func TestAThreadKnowsTheFilesThatAreGone(t *testing.T) {
	f := newAssistantFilesFixture(t)
	s, id := f.s, f.assistant
	f.write(t, "user-upload/notes.txt", "notes")
	media := ownerMedia(id)
	html, _ := s.markdownWithMedia(id, "[it](assistant-files/was.md)", media, -1)
	if want := `<a href="` + media.base + `assistant-files/was.md" data-chat-file-gone="assistant-files/was.md">it</a>`; !strings.Contains(string(html), want) {
		t.Errorf("want %s in %s", want, html)
	}
	message := assistant.Message{ID: "m1", Role: assistant.RoleUser, Attachments: []assistant.Attachment{
		{Name: "notes.txt", Media: "file"}, {Name: "was.txt", Media: "file"}, {Name: "was.png", Media: "image"},
	}}
	files := s.messageView(id, message, false, false, "", "", media).Attachments
	if files[0].Open.Path != "user-upload/notes.txt" || files[0].Gone != "" {
		t.Errorf("the file that stands: %+v", files[0])
	}
	if files[1].Open.Path != "" || files[1].Gone != "user-upload/was.txt" {
		t.Errorf("the file that is gone: %+v", files[1])
	}
	if files[2].Open.Path != "" || files[2].Gone != "" {
		t.Errorf("the picture: %+v", files[2])
	}
}

func TestALinkWithSpacesReadsAlikeOnThePageAndInAChat(t *testing.T) {
	f := newAssistantFilesFixture(t)
	s, id := f.s, f.assistant
	f.write(t, "user-upload/Bild von iOS.jpg", "picture")
	f.write(t, "assistant-files/Größe  (1) neu.md", "words")
	const answer = "Here ![Bild von iOS](user-upload/Bild von iOS.jpg) and [it](assistant-files/Größe  (1) neu.md \"title\"), `[c](user-upload/Bild von iOS.jpg)`, [no](user-upload/not there.jpg)."
	media := ownerMedia(id)
	html := string(s.messageView(id, assistant.Message{ID: "m1", Role: assistant.RoleAssistant, State: assistant.StateComplete, Content: answer}, false, false, "", "", media).HTML)
	for _, want := range []string{
		`<img src="` + media.base + `user-upload/Bild%20von%20iOS.jpg" alt="Bild von iOS"`,
		`<a href="` + media.base + `assistant-files/Gr%C3%B6%C3%9Fe%20%20%281%29%20neu.md" download>it</a>`,
		`data-chat-file-open="assistant-files/Größe  (1) neu.md"`,
		`<code>[c](user-upload/Bild von iOS.jpg)</code>`,
		`[no](user-upload/not there.jpg)`,
	} {
		if !strings.Contains(html, want) {
			t.Errorf("want %s in %s", want, html)
		}
	}
	typed := s.messageView(id, assistant.Message{ID: "m2", Role: assistant.RoleUser, State: assistant.StateComplete, Content: answer}, false, false, "", "", media)
	if strings.Contains(string(typed.HTML), "<img") || strings.Contains(string(typed.HTML), "&lt;user-upload") {
		t.Errorf("the user's words read %s", typed.HTML)
	}

	state := t.TempDir()
	conversations, workspace, err := assistant.New(state, oneCoder{}, assistant.Cockpit{StateDir: state})
	if err != nil {
		t.Fatal(err)
	}
	created, err := conversations.Create("claude")
	if err != nil {
		t.Fatal(err)
	}
	writeFiles(t, workspace.Dir(created.ID), "user-upload/Bild von iOS.jpg", "assistant-files/Größe  (1) neu.md")
	created.Messages = []assistant.Message{
		{ID: "m1", Role: assistant.RoleUser, State: assistant.StateComplete, Content: answer},
		{ID: "m2", Role: assistant.RoleAssistant, State: assistant.StateComplete, Content: answer},
	}
	assistant.NewStore(state).Save(created)
	thread, _ := chatAssistants{s: &Server{assistants: conversations, workspace: workspace}, source: assistant.FromSlack}.Read(created.ID)
	if len(thread.Messages) != 2 || thread.Messages[0].Text != answer {
		t.Fatalf("the user's words went out as %+v", thread.Messages)
	}
	if got := markdown.LinkTargets(thread.Messages[1].Text); !slices.Equal(got, []string{"user-upload/Bild von iOS.jpg", "assistant-files/Größe  (1) neu.md"}) {
		t.Errorf("a chat gets the links %q", got)
	}

	s = &Server{assistants: conversations, workspace: workspace}
	if _, err := conversations.SetPin(created.ID, "m2", true); err != nil {
		t.Fatal(err)
	}
	if pins := s.pinsData(created, "", "You").Pins; len(pins) != 1 || !strings.HasPrefix(pins[0].Text, "Here Bild von iOS and it, ") {
		t.Errorf("the pin reads %+v", pins)
	}
	for rel, reached := range map[string]bool{"user-upload/Bild von iOS.jpg": true, "assistant-files/Größe  (1) neu.md": true, "user-upload/not there.jpg": false} {
		if s.guestLinksFile(created, rel) != reached {
			t.Errorf("a guest reaches %s: %t", rel, !reached)
		}
	}
}
