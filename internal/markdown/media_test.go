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

// A picture an answer shows stands in a link to its file, the one a keyboard
// reaches and the chat's viewer opens from. A picture the answer already put
// in a link keeps that link alone.
func TestMediaImageStandsInALinkToItsFile(t *testing.T) {
	resolve := sizedResolver(Media{URL: "/media/shot.png", Kind: "image"})
	html, _, err := RenderGFMWithMediaAround("![the board](shot.png)\n", resolve, -1)
	if err != nil {
		t.Fatalf("render: %v", err)
	}
	if !strings.Contains(html, `<a href="/media/shot.png" target="_blank" rel="noopener"><img src="/media/shot.png" alt="the board" class="dc-assistant-media"></a>`) {
		t.Fatalf("the picture stands in no link to its file: %q", html)
	}
	linked, _, err := RenderGFMWithMediaAround("[![the board](shot.png)](https://example.com/board)\n", resolve, -1)
	if err != nil {
		t.Fatalf("render: %v", err)
	}
	if strings.Count(linked, "<a ") != 1 || !strings.Contains(linked, `href="https://example.com/board"`) || !strings.Contains(linked, `src="/media/shot.png"`) {
		t.Fatalf("a linked picture lost its own link or got a second one: %q", linked)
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
