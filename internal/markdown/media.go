package markdown

import (
	"bytes"
	"fmt"
	"path"
	"strconv"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/renderer"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

// Media describes how one file an answer points at should be shown.
type Media struct {
	// URL is where the browser loads the file.
	URL string
	// Kind is image, video, audio, file or KindGone.
	Kind string
	// Width and Height are the size a picture or a clip is shown at, zero when
	// the resolver could not read it. They are rendered as the element's
	// attributes, which is what reserves its space before it has arrived:
	// without them every picture and clip in a long answer pushes the text
	// under it down the moment it decodes.
	Width  int
	Height int
	// Lazy loads the file only once it is needed: a picture as it nears the
	// screen, decoded off the thread that scrolls, a clip or a recording when
	// it plays. Its box stands from the start all the same.
	Lazy bool
	// Open is empty for a file that cannot be viewed beside the thread. For
	// KindGone it holds the path alone.
	Open FileOpen
}

// KindGone is a file that is missing when its message is rendered.
const KindGone = "gone"

// GoneAttribute holds the path on the link, @dc/chat-files looks for the file
// again on a click.
const GoneAttribute = "data-chat-file-gone"

// FileOpen is the control after a file's link that opens the file beside the
// thread. URL is what it opens in a new tab.
type FileOpen struct{ Path, URL string }

// Control renders no text, so nothing of it reaches a quote or a copy.
func (o FileOpen) Control() string {
	if o.Path == "" {
		return ""
	}
	escape := func(s string) string { return string(util.EscapeHTML([]byte(s))) }
	return `<a href="` + escape(o.URL) + `" class="dc-chat-file" title="Open in Files" aria-label="Open ` + escape(path.Base(o.Path)) + ` in Files" data-chat-file-open="` + escape(o.Path) + `"><i class="ti ti-eye" aria-hidden="true"></i></a>`
}

// MediaResolver maps a destination as written in the Markdown onto a Media.
// Returning false leaves the node to the default rendering, which is what
// every external link and image gets.
type MediaResolver func(destination string) (Media, bool)

// RenderGFMWithMediaAround renders Markdown like RenderGFM, except that a link
// or an image pointing at a file the resolver claims becomes a real player: an
// answer that writes ![](out.mp4) gets a video element instead of a broken
// image. Raw HTML stays disabled, so model output still cannot inject markup,
// and every URL in the result comes from the resolver, never from the model.
//
// The result is cut around the block Fences(src) holds at index: the HTML of
// what stands before that block and of what stands after it. The document is
// parsed once, so a reference link on one side of the cut resolves against a
// definition on the other. An index Fences does not hold renders the whole
// document into before.
func RenderGFMWithMediaAround(src string, resolve MediaResolver, index int) (string, string, error) {
	md := mediaMarkdown(resolve)
	source := []byte(src)
	doc := md.Parser().Parse(text.NewReader(source))
	fences := topFences(doc)
	var before, after bytes.Buffer
	if index < 0 || index >= len(fences) {
		err := md.Renderer().Render(&before, source, doc)
		return before.String(), "", err
	}
	out := &before
	for n := doc.FirstChild(); n != nil; n = n.NextSibling() {
		if n == fences[index] {
			out = &after
			continue
		}
		if err := md.Renderer().Render(out, source, n); err != nil {
			return "", "", err
		}
	}
	return before.String(), after.String(), nil
}

func mediaMarkdown(resolve MediaResolver) goldmark.Markdown {
	return goldmark.New(
		goldmark.WithExtensions(extension.GFM),
		goldmark.WithParserOptions(parser.WithASTTransformers(
			util.Prioritized(&mediaTransformer{resolve: resolve}, 100),
		), externalLinks()),
		goldmark.WithRendererOptions(renderer.WithNodeRenderers(
			util.Prioritized(&mediaRenderer{}, 100),
		)),
		codeCopies(),
	)
}

// mediaClass is what the stylesheet sizes a picture or a clip by, the same
// class on every one of them, whether this package renders it or goldmark
// does.
const mediaClass = "dc-assistant-media"

// kindMedia is the node the transformer puts in place of a claimed link or
// image that is not a still image. A dedicated node keeps the default
// renderers untouched for everything else.
var kindMedia = ast.NewNodeKind("DevCockpitMedia")

type mediaNode struct {
	ast.BaseInline
	media Media
	label string
}

func (n *mediaNode) Kind() ast.NodeKind { return kindMedia }

func (n *mediaNode) Dump(source []byte, level int) {
	ast.DumpHelper(n, source, level, map[string]string{"url": n.media.URL, "kind": n.media.Kind}, nil)
}

// mediaTransformer rewrites the claimed destinations. A still image only needs
// its destination and its size set, goldmark's own image renderer then does
// the right thing; the other kinds are replaced by a media node. A still image
// that stands in no link gets the link to its own file a linked picture has,
// so every picture of a thread is one thing to focus and to open.
type mediaTransformer struct{ resolve MediaResolver }

func (t *mediaTransformer) Transform(doc *ast.Document, reader text.Reader, _ parser.Context) {
	source := reader.Source()
	type replacement struct {
		parent ast.Node
		node   ast.Node
		with   *mediaNode
	}
	var pending []replacement
	var unlinked []*ast.Image

	_ = ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		var destination []byte
		var label string
		switch node := n.(type) {
		case *ast.Image:
			destination, label = node.Destination, string(node.Text(source))
		case *ast.Link:
			destination, label = node.Destination, string(nodeText(node, source))
		default:
			return ast.WalkContinue, nil
		}
		media, ok := t.resolve(string(destination))
		if !ok {
			return ast.WalkContinue, nil
		}
		if media.Kind == KindGone {
			if link, isLink := n.(*ast.Link); isLink {
				link.Destination = []byte(media.URL)
				link.SetAttributeString(GoneAttribute, []byte(media.Open.Path))
			}
			return ast.WalkContinue, nil
		}
		if media.Kind == "image" {
			if image, isImage := n.(*ast.Image); isImage {
				image.Destination = []byte(media.URL)
				image.SetAttributeString("class", mediaClass)
				setSize(image, media)
				if media.Lazy {
					image.SetAttributeString("loading", "lazy")
					image.SetAttributeString("decoding", "async")
				}
				if !inLink(image) {
					unlinked = append(unlinked, image)
				}
				return ast.WalkContinue, nil
			}
		}
		if label == "" {
			label = media.URL
		}
		pending = append(pending, replacement{parent: n.Parent(), node: n, with: &mediaNode{media: media, label: label}})
		return ast.WalkSkipChildren, nil
	})

	for _, r := range pending {
		if r.parent != nil {
			r.parent.ReplaceChild(r.parent, r.node, r.with)
		}
	}
	for _, image := range unlinked {
		parent := image.Parent()
		if parent == nil {
			continue
		}
		link := ast.NewLink()
		link.Destination = image.Destination
		link.SetAttributeString("target", "_blank")
		link.SetAttributeString("rel", "noopener")
		parent.ReplaceChild(parent, image, link)
		link.AppendChild(link, image)
	}
}

func inLink(n ast.Node) bool {
	for p := n.Parent(); p != nil; p = p.Parent() {
		if _, ok := p.(*ast.Link); ok {
			return true
		}
	}
	return false
}

// setSize puts the pixel size on an image node. goldmark's own image renderer
// writes the attributes out of the node's attributes, so the picture carries
// its box without this package rendering it. A resolver that does not know the
// size sets nothing, and the image renders as it did before.
func setSize(image *ast.Image, media Media) {
	if media.Width <= 0 || media.Height <= 0 {
		return
	}
	image.SetAttributeString("width", strconv.Itoa(media.Width))
	image.SetAttributeString("height", strconv.Itoa(media.Height))
	image.SetAttributeString("style", mediaRatioStyle(media))
}

// sizeAttributes is the same box for the media this package renders itself: a
// link that points at a picture, and every clip.
func sizeAttributes(media Media) string {
	if media.Width <= 0 || media.Height <= 0 {
		return ""
	}
	return fmt.Sprintf(` width="%d" height="%d" style="%s"`, media.Width, media.Height, mediaRatioStyle(media))
}

// mediaRatioStyle hands the stylesheet the ratio the attributes describe. The
// two are not the same thing to a browser: the width attribute is a width the
// layout may no longer choose, so a cap on the height clamps the height alone
// and draws the picture out of shape. With the ratio the stylesheet writes
// that cap as the width it allows, and the height follows from it. A picture
// whose size nobody could read carries neither, and both stay auto, which is
// the one case a browser keeps the ratio by itself.
func mediaRatioStyle(media Media) string {
	return fmt.Sprintf("--dc-media-ratio:%d/%d", media.Width, media.Height)
}

// ClipViewControl follows every clip of a thread and opens the clip in the
// viewer. It stands under the clip rather than over it, where the players of
// some browsers draw buttons of their own. The server renders it with the
// clip, so the thread has its height before any script runs.
const ClipViewControl = `<button type="button" class="btn btn-sm align-self-start mt-1" data-lightbox-clip><i class="ti ti-arrows-maximize me-1" aria-hidden="true"></i>View</button>`

// mediaRenderer renders the media node. preload is metadata at most and none
// for lazy media: a phone opening a long transcript must not start pulling
// every video in it.
type mediaRenderer struct{}

func (r *mediaRenderer) RegisterFuncs(reg renderer.NodeRendererFuncRegisterer) {
	reg.Register(kindMedia, r.render)
}

func (r *mediaRenderer) render(w util.BufWriter, _ []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
	if !entering {
		return ast.WalkContinue, nil
	}
	n := node.(*mediaNode)
	url := util.EscapeHTML(util.URLEscape([]byte(n.media.URL), true))
	label := util.EscapeHTML([]byte(n.label))
	loading, preload := "", "metadata"
	if n.media.Lazy {
		loading, preload = ` loading="lazy" decoding="async"`, "none"
	}
	switch n.media.Kind {
	case "image":
		fmt.Fprintf(w, `<a href="%s" target="_blank" rel="noopener"><img src="%s" alt="%s" class="%s"%s%s></a>`, url, url, label, mediaClass, loading, sizeAttributes(n.media))
	case "video":
		fmt.Fprintf(w, `<video src="%s" class="%s"%s controls playsinline preload="%s"></video>`, url, mediaClass, sizeAttributes(n.media), preload)
		if !inLink(n) {
			_, _ = w.WriteString(ClipViewControl)
		}
	case "audio":
		fmt.Fprintf(w, `<audio src="%s" class="dc-assistant-audio" controls preload="%s"></audio>`, url, preload)
	default:
		fmt.Fprintf(w, `<a href="%s" download>%s</a>%s`, url, label, n.media.Open.Control())
	}
	return ast.WalkSkipChildren, nil
}

// nodeText collects the plain text under a node, used as a link label.
func nodeText(n ast.Node, source []byte) []byte {
	var b bytes.Buffer
	for child := n.FirstChild(); child != nil; child = child.NextSibling() {
		if t, ok := child.(*ast.Text); ok {
			b.Write(t.Segment.Value(source))
			continue
		}
		b.Write(nodeText(child, source))
	}
	return b.Bytes()
}
