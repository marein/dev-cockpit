package web

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/marein/dev-cockpit/internal/assistant"
	"github.com/marein/dev-cockpit/internal/web/render"
)

func writeShot(t *testing.T, path string, width, height int) {
	t.Helper()
	src := image.NewRGBA(image.Rect(0, 0, width, height))
	src.Set(0, 0, color.RGBA{R: 9, G: 9, B: 9, A: 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, src); err != nil {
		t.Fatalf("encode: %v", err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(path, buf.Bytes(), 0o600); err != nil {
		t.Fatalf("write: %v", err)
	}
}

// Both ways a picture reaches the transcript carry their pixel size: a file
// the user attached, and one an answer points at. The size is what holds the
// space open, so a conversation full of screenshots stops rearranging itself
// under the reader while the pictures arrive.
func TestAPictureInTheTranscriptCarriesItsSize(t *testing.T) {
	stateDir := t.TempDir()
	conversations, workspace, err := assistant.New(stateDir, oneCoder{}, assistant.Cockpit{StateDir: stateDir})
	if err != nil {
		t.Fatalf("assistant: %v", err)
	}
	s := &Server{assistants: conversations, workspace: workspace}
	const id = "11111111-1111-4111-8111-111111111111"
	uploads, err := conversations.UploadDir(id)
	if err != nil {
		t.Fatalf("upload dir: %v", err)
	}
	shot := filepath.Join(uploads, "board.png")
	writeShot(t, shot, 1280, 800)
	// And a picture an answer points at sits in the files folder.
	writeShot(t, filepath.Join(workspace.Dir(id), "assistant-files", "board.png"), 1280, 800)

	view := s.assistantMessageView(id, assistant.Message{
		ID:          "m1",
		Role:        assistant.RoleUser,
		Content:     "look at this",
		Attachments: []assistant.Attachment{{Name: "board.png", Path: shot, Media: "image", Size: 4096}},
	}, false, true, "Claude")
	if len(view.Attachments) != 1 {
		t.Fatalf("want one attachment, got %d", len(view.Attachments))
	}
	if view.Attachments[0].Width != 1280 || view.Attachments[0].Height != 800 {
		t.Fatalf("the attachment reads as %dx%d, want 1280x800", view.Attachments[0].Width, view.Attachments[0].Height)
	}

	answer := s.assistantMessageView(id, assistant.Message{
		ID:      "m2",
		Role:    assistant.RoleAssistant,
		Content: "![the board](assistant-files/board.png)",
		State:   assistant.StateComplete,
	}, false, true, "Claude")
	html := string(answer.HTML)
	for _, want := range []string{`width="1280"`, `height="800"`} {
		if !strings.Contains(html, want) {
			t.Fatalf("want %s in the answer, got %q", want, html)
		}
	}
}

// Everything that is not a picture is left alone: no file is opened for it,
// and nothing in the view pretends to know a box.
func TestAFileThatIsNoPictureCarriesNoSize(t *testing.T) {
	stateDir := t.TempDir()
	conversations, workspace, err := assistant.New(stateDir, oneCoder{}, assistant.Cockpit{StateDir: stateDir})
	if err != nil {
		t.Fatalf("assistant: %v", err)
	}
	s := &Server{assistants: conversations, workspace: workspace}
	const id = "11111111-1111-4111-8111-111111111111"
	uploads, err := conversations.UploadDir(id)
	if err != nil {
		t.Fatalf("upload dir: %v", err)
	}
	notes := filepath.Join(uploads, "notes.txt")
	writeShot(t, filepath.Join(uploads, "keep.png"), 10, 10)
	if err := os.WriteFile(notes, []byte("no picture"), 0o600); err != nil {
		t.Fatalf("write: %v", err)
	}

	view := s.assistantMessageView(id, assistant.Message{
		ID:          "m1",
		Role:        assistant.RoleUser,
		Attachments: []assistant.Attachment{{Name: "notes.txt", Path: notes, Media: "file", Size: 10}},
	}, false, true, "Claude")
	if view.Attachments[0].Width != 0 || view.Attachments[0].Height != 0 {
		t.Fatalf("a text file came back with a box: %dx%d", view.Attachments[0].Width, view.Attachments[0].Height)
	}
}

// The owner's thread and a guest's load a picture only as it nears the screen
// and a clip only once it plays, in the box its size reserves, a guest's under
// the link's address.
func TestAThreadLoadsItsMediaOnlyOnceNeeded(t *testing.T) {
	sa := newSharedAssistant(t)
	s, id := sa.s, sa.id
	uploads, err := s.assistants.UploadDir(id)
	if err != nil {
		t.Fatalf("upload dir: %v", err)
	}
	shot := filepath.Join(uploads, "board.png")
	writeShot(t, shot, 1280, 800)
	writeShot(t, filepath.Join(s.workspace.Dir(id), "assistant-files", "board.png"), 1280, 800)
	message := assistant.Message{
		ID:      "m1",
		Role:    assistant.RoleAssistant,
		State:   assistant.StateComplete,
		Content: "![the board](assistant-files/board.png)",
		Attachments: []assistant.Attachment{
			{Name: "board.png", Path: shot, Media: "image", Size: 4096},
			{Name: "run.webm", Path: filepath.Join(uploads, "run.webm"), Media: "video", Size: 4096},
			{Name: "memo.wav", Path: filepath.Join(uploads, "memo.wav"), Media: "audio", Size: 4096},
		},
	}
	owner := renderTemplate(t, testTemplates(t), "chat_message.gohtml", render.ChatMessageData{Message: s.assistantMessageView(id, message, false, true, "claude")})
	if strings.Count(owner, `loading="lazy" decoding="async"`) != 2 || strings.Count(owner, `preload="none"`) != 2 || strings.Contains(owner, `preload="metadata"`) || strings.Count(owner, `width="1280"`) != 2 {
		t.Fatalf("want both pictures lazy in their box and both players preloading nothing: %s", owner)
	}
	store := assistant.NewStore(s.cfg.StateDir)
	inst, _ := store.Load(id)
	inst.Messages = []assistant.Message{message}
	store.Save(inst)
	base := sa.link(t, nil, id) + "/assistants/" + id
	guest := sa.guest(base).Body.String()
	if strings.Count(guest, `loading="lazy" decoding="async"`) != 2 || strings.Count(guest, `preload="none"`) != 2 || strings.Contains(guest, `preload="metadata"`) || strings.Count(guest, `width="1280"`) != 2 ||
		strings.Count(guest, `src="`+base+`/media/`) != 4 || strings.Contains(guest, `src="/assistants/`) {
		t.Fatalf("want the guest's pictures lazy in their box under the link and its players preloading nothing: %s", guest)
	}
}

// A WebP and an SVG reserve their box like a PNG, for the owner and for a
// guest, attached and pointed at by an answer; an SVG with a shape and no
// size and one nobody can read stand without one, the way they always did.
func TestAWebPAndAnSVGCarryTheirSizeForOwnerAndGuest(t *testing.T) {
	sa := newSharedAssistant(t)
	s, id := sa.s, sa.id
	uploads, err := s.assistants.UploadDir(id)
	if err != nil {
		t.Fatalf("upload dir: %v", err)
	}
	files := filepath.Join(s.workspace.Dir(id), assistant.FilesDirName)
	samples := map[string]string{"photo.webp": "extended.webp", "chart.svg": "graphviz.svg", "wide.svg": "viewbox.svg", "broken.svg": "malformed.svg"}
	var attachments []assistant.Attachment
	for name, sample := range samples {
		data, err := os.ReadFile(filepath.Join("..", "filesystem", "testdata", "images", sample))
		if err != nil {
			t.Fatalf("read %s: %v", sample, err)
		}
		for _, dir := range []string{uploads, files} {
			if err := os.MkdirAll(dir, 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, name), data, 0o600); err != nil {
				t.Fatal(err)
			}
		}
		attachments = append(attachments, assistant.Attachment{Name: name, Path: filepath.Join(uploads, name), Media: "image", Size: int64(len(data))})
	}
	message := assistant.Message{
		ID:          "m1",
		Role:        assistant.RoleAssistant,
		State:       assistant.StateComplete,
		Content:     "![p](assistant-files/photo.webp) ![c](assistant-files/chart.svg) ![w](assistant-files/wide.svg) ![b](assistant-files/broken.svg)",
		Attachments: attachments,
	}
	pictures := regexp.MustCompile(`<img [^>]*>`)
	check := func(who, html string) {
		t.Helper()
		for _, want := range []string{`width="64" height="40" style="--dc-media-ratio:64/40"`, `width="83" height="155" style="--dc-media-ratio:83/155"`} {
			if strings.Count(html, want) != 2 {
				t.Fatalf("%s: want the attachment and the answer's picture with %s: %s", who, want, html)
			}
		}
		unsized := map[string]int{}
		for _, img := range pictures.FindAllString(html, -1) {
			for _, name := range []string{"wide.svg", "broken.svg"} {
				if strings.Contains(img, name) {
					unsized[name]++
					if strings.Contains(img, "width=") || strings.Contains(img, "--dc-media-ratio") {
						t.Fatalf("%s: %s got a box: %s", who, name, img)
					}
				}
			}
		}
		if unsized["wide.svg"] != 2 || unsized["broken.svg"] != 2 {
			t.Fatalf("%s: want both SVGs without a size twice, got %v: %s", who, unsized, html)
		}
	}
	check("owner", renderTemplate(t, testTemplates(t), "chat_message.gohtml", render.ChatMessageData{Message: s.assistantMessageView(id, message, false, true, "claude")}))
	store := assistant.NewStore(s.cfg.StateDir)
	inst, _ := store.Load(id)
	inst.Messages = []assistant.Message{message}
	store.Save(inst)
	check("guest", sa.guest(sa.link(t, nil, id)+"/assistants/"+id).Body.String())
}
