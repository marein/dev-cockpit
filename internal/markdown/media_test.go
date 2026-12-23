package markdown

import (
	"strings"
	"testing"
)

func sizedResolver(media Media) MediaResolver {
	return func(destination string) (Media, bool) {
		if strings.HasPrefix(destination, "shot") {
			return media, true
		}
		return Media{}, false
	}
}

// A picture an answer points at renders with its pixel size, which is what
// holds its space open while the browser is still loading it.
func TestMediaImageCarriesItsSize(t *testing.T) {
	html, _, err := RenderGFMWithMediaAround("![the board](shot.png)\n", sizedResolver(Media{URL: "/media/shot.png", Kind: "image", Width: 1280, Height: 800}), -1)
	if err != nil {
		t.Fatalf("render: %v", err)
	}
	for _, want := range []string{`src="/media/shot.png"`, `alt="the board"`, `class="dc-assistant-media"`, `width="1280"`, `height="800"`, `style="--dc-media-ratio:1280/800"`} {
		if !strings.Contains(html, want) {
			t.Fatalf("want %s in %q", want, html)
		}
	}
}

// The same for the other way an answer points at a picture, a link the
// resolver claims: that one this package renders itself.
func TestMediaLinkToAnImageCarriesItsSize(t *testing.T) {
	html, _, err := RenderGFMWithMediaAround("[the board](shot.png)\n", sizedResolver(Media{URL: "/media/shot.png", Kind: "image", Width: 640, Height: 400}), -1)
	if err != nil {
		t.Fatalf("render: %v", err)
	}
	for _, want := range []string{`class="dc-assistant-media"`, `width="640"`, `height="400"`, `style="--dc-media-ratio:640/400"`} {
		if !strings.Contains(html, want) {
			t.Fatalf("want %s in %q", want, html)
		}
	}
}

// A clip an answer points at holds its box the same way.
func TestMediaVideoCarriesItsSize(t *testing.T) {
	html, _, err := RenderGFMWithMediaAround("![the run](shot.mp4)\n", sizedResolver(Media{URL: "/media/shot.mp4", Kind: "video", Width: 360, Height: 640}), -1)
	if err != nil {
		t.Fatalf("render: %v", err)
	}
	for _, want := range []string{`<video src="/media/shot.mp4"`, `width="360"`, `height="640"`, `style="--dc-media-ratio:360/640"`, `preload="metadata"`} {
		if !strings.Contains(html, want) {
			t.Fatalf("want %s in %q", want, html)
		}
	}
	bare, _, err := RenderGFMWithMediaAround("![the run](shot.mp4)\n", sizedResolver(Media{URL: "/media/shot.mp4", Kind: "video"}), -1)
	if err != nil {
		t.Fatalf("render: %v", err)
	}
	if strings.Contains(bare, "width=") || strings.Contains(bare, "--dc-media-ratio") {
		t.Fatalf("want no size in %q", bare)
	}
}

// A size the resolver could not read says nothing at all: no empty attributes,
// no zeros, because a zero box is a picture the browser would never show.
func TestMediaWithoutASizeSaysNothing(t *testing.T) {
	for _, src := range []string{"![the board](shot.png)\n", "[the board](shot.png)\n"} {
		html, _, err := RenderGFMWithMediaAround(src, sizedResolver(Media{URL: "/media/shot.png", Kind: "image"}), -1)
		if err != nil {
			t.Fatalf("render: %v", err)
		}
		if strings.Contains(html, "width=") || strings.Contains(html, "height=") || strings.Contains(html, "--dc-media-ratio") {
			t.Fatalf("want no size in %q", html)
		}
	}
}

// Everything the resolver does not claim keeps the plain rendering, size or
// not: an image on the web is nobody's file here.
func TestMediaLeavesForeignImagesAlone(t *testing.T) {
	html, _, err := RenderGFMWithMediaAround("![out there](https://example.test/a.png)\n", sizedResolver(Media{URL: "/media/shot.png", Kind: "image", Width: 10, Height: 10}), -1)
	if err != nil {
		t.Fatalf("render: %v", err)
	}
	if !strings.Contains(html, `src="https://example.test/a.png"`) || strings.Contains(html, "width=") {
		t.Fatalf("the foreign image was touched: %q", html)
	}
}

// Lazy media loads only once it is needed, in the box its size reserves: a
// picture as it nears the screen, a clip or a recording when it plays.
func TestLazyMediaLoadsOnlyOnceNeeded(t *testing.T) {
	picture := Media{URL: "/media/shot.png", Kind: "image", Width: 640, Height: 400, Lazy: true}
	for _, c := range []struct {
		src   string
		media Media
		wants []string
	}{
		{"![the board](shot.png)\n", picture, []string{`loading="lazy"`, `decoding="async"`, `width="640"`, `height="400"`}},
		{"[the board](shot.png)\n", picture, []string{`loading="lazy"`, `decoding="async"`, `width="640"`, `height="400"`}},
		{"![the run](shot.mp4)\n", Media{URL: "/media/shot.mp4", Kind: "video", Width: 640, Height: 400, Lazy: true}, []string{`<video src="/media/shot.mp4"`, `preload="none"`, `width="640"`}},
		{"![the memo](shot.wav)\n", Media{URL: "/media/shot.wav", Kind: "audio", Lazy: true}, []string{`<audio src="/media/shot.wav"`, `preload="none"`}},
	} {
		html, _, err := RenderGFMWithMediaAround(c.src, sizedResolver(c.media), -1)
		if err != nil {
			t.Fatalf("render: %v", err)
		}
		for _, want := range c.wants {
			if !strings.Contains(html, want) || strings.Contains(html, `preload="metadata"`) {
				t.Fatalf("want %s and no metadata preload in %q", want, html)
			}
		}
	}
}

// A picture an answer shows stands in a link to its own file, the way a
// linked picture does, so every picture of a thread takes the focus and opens
// the same way. One that already stands in a link keeps that link alone.
func TestMediaImageLinksItsOwnFile(t *testing.T) {
	picture := sizedResolver(Media{URL: "/media/shot.png", Kind: "image", Width: 640, Height: 400})
	for _, c := range []struct {
		src  string
		want string
	}{
		{"![the board](shot.png)\n", `<a href="/media/shot.png" target="_blank" rel="noopener"><img src="/media/shot.png" alt="the board"`},
		{"| a |\n| - |\n| ![the board](shot.png) |\n", `<td><a href="/media/shot.png" target="_blank" rel="noopener"><img src="/media/shot.png"`},
		{"[the board](shot.png)\n", `<a href="/media/shot.png" target="_blank" rel="noopener"><img src="/media/shot.png" alt="the board"`},
		{"[![the board](shot.png)](https://example.test/)\n", `<a href="https://example.test/" target="_blank" rel="noopener noreferrer"><img src="/media/shot.png"`},
	} {
		html, _, err := RenderGFMWithMediaAround(c.src, picture, -1)
		if err != nil {
			t.Fatalf("render: %v", err)
		}
		if !strings.Contains(html, c.want) || strings.Count(html, "<a ") != 1 {
			t.Fatalf("want one link %s in %q", c.want, html)
		}
	}
	foreign, _, err := RenderGFMWithMediaAround("![out there](https://example.test/a.png)\n", picture, -1)
	if err != nil {
		t.Fatalf("render: %v", err)
	}
	if strings.Contains(foreign, "<a ") {
		t.Fatalf("a foreign image got a link: %q", foreign)
	}
}

// A clip an answer shows has the control that opens it in the viewer right
// after it, the same markup a clip attached to a message has. One in a link
// elsewhere gets none, a button inside a link would follow the link.
func TestMediaVideoHasItsViewControl(t *testing.T) {
	clip := sizedResolver(Media{URL: "/media/shot.mp4", Kind: "video", Width: 640, Height: 360})
	for _, src := range []string{"![the run](shot.mp4)\n", "- ![the run](shot.mp4)\n", "| a |\n| - |\n| ![the run](shot.mp4) |\n", "[the run](shot.mp4)\n"} {
		html, _, err := RenderGFMWithMediaAround(src, clip, -1)
		if err != nil {
			t.Fatalf("render: %v", err)
		}
		if !strings.Contains(html, `preload="metadata"></video>`+ClipViewControl) || strings.Count(html, "data-lightbox-clip") != 1 {
			t.Fatalf("want the clip followed by its control in %q", html)
		}
	}
	linked, _, err := RenderGFMWithMediaAround("[![the run](shot.mp4)](https://example.test/)\n", clip, -1)
	if err != nil {
		t.Fatalf("render: %v", err)
	}
	if !strings.Contains(linked, "<video ") || strings.Contains(linked, "data-lightbox-clip") {
		t.Fatalf("a clip in a link got a control: %q", linked)
	}
	audio, _, err := RenderGFMWithMediaAround("![the tune](shot.mp3)\n", sizedResolver(Media{URL: "/media/shot.mp3", Kind: "audio"}), -1)
	if err != nil {
		t.Fatalf("render: %v", err)
	}
	if strings.Contains(audio, "data-lightbox-clip") {
		t.Fatalf("a recording got a control: %q", audio)
	}
}

func TestMediaFileHasItsOpenControl(t *testing.T) {
	open := FileOpen{Path: `a"b/<x>.md`, URL: `/editor?file=a&b`}
	html, _, err := RenderGFMWithMediaAround("See [the *plan*](shot.md), then.\n", sizedResolver(Media{URL: "/media/shot.md", Kind: "file", Open: open}), -1)
	if err != nil {
		t.Fatalf("render: %v", err)
	}
	want := `<p>See <a href="/media/shot.md" download>the plan</a><a href="/editor?file=a&amp;b" class="dc-chat-file" title="Open in Files" aria-label="Open &lt;x&gt;.md in Files" data-chat-file-open="a&quot;b/&lt;x&gt;.md"><i class="ti ti-eye" aria-hidden="true"></i></a>, then.</p>`
	if strings.TrimSpace(html) != want {
		t.Fatalf("want %s in %q", want, html)
	}
	bare, _, err := RenderGFMWithMediaAround("[the plan](shot.zip)\n", sizedResolver(Media{URL: "/media/shot.zip", Kind: "file"}), -1)
	if err != nil {
		t.Fatalf("render: %v", err)
	}
	if strings.TrimSpace(bare) != `<p><a href="/media/shot.zip" download>the plan</a></p>` {
		t.Fatalf("a file without a view got a control: %q", bare)
	}
}

func TestMediaMarksALinkToAGoneFile(t *testing.T) {
	gone := sizedResolver(Media{URL: "/media/shot.md", Kind: KindGone, Open: FileOpen{Path: `a"b/<shot>.md`}})
	html, _, err := RenderGFMWithMediaAround("[the *plan*](shot.md) ![pic](shot.png)\n", gone, -1)
	if err != nil {
		t.Fatalf("render: %v", err)
	}
	if want := `<p><a href="/media/shot.md" data-chat-file-gone="a&quot;b/&lt;shot&gt;.md">the <em>plan</em></a> <img src="shot.png" alt="pic"></p>`; strings.TrimSpace(html) != want {
		t.Fatalf("got  %s\nwant %s", html, want)
	}
}
