package web

import (
	"os"
	"strings"
	"testing"

	"github.com/marein/dev-cockpit/internal/assistant"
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
