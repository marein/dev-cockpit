package render

import (
	"strings"
	"testing"

	"github.com/marein/dev-cockpit/internal/share"
)

// The picture editor stands once beside the page region, for the owner and for
// a guest, whose message box attaches pictures too, and not on the login. Its tools are pen, text, arrow,
// rectangle and crop, each an icon with a name for a screen reader, six
// colors and three sizes with one of each picked, undo, redo and Save, the
// field of a text with its move, delete and place buttons and the crop's
// Apply, and the tray it is opened from keeps a plain chip at its own height
// beside a picture's.
func TestThePictureEditorStandsOnTheOwnersAndTheGuestsPages(t *testing.T) {
	owner := renderPart(t, "app_close.gohtml", Page{User: "admin"})
	guest := renderPart(t, "app_close.gohtml", Page{Access: guestOf(share.KindAssistant)})
	login := renderPart(t, "app_close.gohtml", Page{})
	if strings.Count(owner, "<dc-image-editor>") != 1 || strings.Count(guest, "<dc-image-editor>") != 1 || strings.Contains(login, "dc-image-editor") {
		t.Fatalf("the editor stands %d times for the owner, %d times for a guest, on the login: %v", strings.Count(owner, "<dc-image-editor>"), strings.Count(guest, "<dc-image-editor>"), strings.Contains(login, "dc-image-editor"))
	}
	for part, want := range map[string]int{
		`name="dc-image-tool"`:                  5,
		`name="dc-image-color"`:                 6,
		`name="dc-image-size"`:                  3,
		` checked>`:                             3,
		`data-image-undo`:                       1,
		`data-image-redo`:                       1,
		`data-image-save`:                       1,
		`data-image-close`:                      1,
		`data-image-crop-apply`:                 1,
		`data-image-text-field`:                 1,
		`data-image-text-move`:                  1,
		`data-image-text-delete`:                1,
		`data-image-text-done`:                  1,
		`data-bs-keyboard="false"`:              1,
		`value="pen" aria-label="Pen" checked>`: 1,
		`value="text" aria-label="Text">`:       1,
		`value="arrow" aria-label="Arrow">`:     1,
		`value="rect" aria-label="Rectangle">`:  1,
		`value="crop" aria-label="Crop">`:       1,
		`for="dc-image-tool-pen" title="Pen"><i class="ti ti-pencil"></i>`:         1,
		`for="dc-image-tool-text" title="Text"><i class="ti ti-letter-t"></i>`:     1,
		`for="dc-image-tool-arrow" title="Arrow"><i class="ti ti-arrow-up-right">`: 1,
		`for="dc-image-tool-rect" title="Rectangle"><i class="ti ti-rectangle">`:   1,
		`for="dc-image-tool-crop" title="Crop"><i class="ti ti-crop"></i>`:         1,
	} {
		if got := strings.Count(owner, part); got != want {
			t.Fatalf("%s stands %d times in the editor, want %d", part, got, want)
		}
	}
	head := renderPart(t, "html_head.gohtml", Page{User: "admin"})
	for _, part := range []string{`"dc-image-editor": "/js/components/image-editor.js"`, `"@dc/picture": "/js/dc/picture.js"`, `"@dc/picture-marks": "/js/dc/picture-marks.js"`, `"@dc/picture-crop": "/js/dc/picture-crop.js"`, `href="/css/image-editor.css"`, `href="/css/chat-end.css"`} {
		if !strings.Contains(head, part) {
			t.Fatalf("the head misses %s", part)
		}
	}
	work := renderAssistantWork(t, AssistantData{ID: "a1", PostURL: "/assistants/a1", UploadURL: "/assistants/a1/user-upload"})
	if !strings.Contains(work, `class="d-flex flex-wrap align-items-center gap-2 mb-2 d-none" data-assistant-attachments`) {
		t.Fatalf("the tray stretches its chips:\n%s", work)
	}
}
