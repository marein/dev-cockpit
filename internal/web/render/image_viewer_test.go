package render

import (
	"strings"
	"testing"

	"github.com/marein/dev-cockpit/internal/share"
)

// The picture viewer stands once beside the page region, for the owner and
// for a guest, who both read a thread. Every control is a button with a name
// for a screen reader, and the head maps its module.
func TestThePictureViewerStandsOnceForTheOwnerAndAGuest(t *testing.T) {
	owner := renderPart(t, "app_close.gohtml", Page{User: "admin"})
	guest := renderPart(t, "app_close.gohtml", Page{Access: guestOf(share.KindAssistant)})
	for who, page := range map[string]string{"owner": owner, "guest": guest} {
		if got := strings.Count(page, "data-image-viewer"); got != 1 {
			t.Fatalf("the viewer stands %d times for the %s, want 1", got, who)
		}
		for part, want := range map[string]int{
			`aria-label="Close" title="Close" data-viewer-close`:                        1,
			`aria-label="Previous picture" title="Previous" data-viewer-prev`:           1,
			`aria-label="Next picture" title="Next" data-viewer-next`:                   1,
			`aria-label="Zoom out" title="Zoom out" data-viewer-zoom-out`:               1,
			`aria-label="Fit to the screen" title="Fit" data-viewer-fit`:                1,
			`aria-label="Zoom in" title="Zoom in" data-viewer-zoom-in`:                  1,
			`download aria-label="Download the original file"`:                          1,
			`<dialog class="dc-image-viewer" tabindex="-1" aria-label="Picture viewer"`: 1,
		} {
			if got := strings.Count(page, part); got != want {
				t.Fatalf("%s stands %d times in the %s's viewer, want %d", part, got, who, want)
			}
		}
	}
	head := renderPart(t, "html_head.gohtml", Page{User: "admin"})
	if !strings.Contains(head, `"@dc/image-viewer": "/js/dc/image-viewer.js"`) {
		t.Fatal("the head does not map @dc/image-viewer")
	}
}

// A picture of a message stands in a link to its file that carries the
// file's size, which the viewer shows without asking the server again.
func TestAnAttachedPictureCarriesItsFileSize(t *testing.T) {
	out := renderAssistantMessage(t, AssistantMessageView{
		ID: "m1", User: true, Author: "You",
		Attachments: []AssistantAttachmentView{{Name: "shot.png", URL: "/media/shot.png", Media: "image", Size: 48213}},
	})
	if !strings.Contains(out, `<a href="/media/shot.png" target="_blank" rel="noopener" data-assistant-file="shot.png" data-size="48213"><img src="/media/shot.png"`) {
		t.Fatalf("the picture's link carries no size:\n%s", out)
	}
}
