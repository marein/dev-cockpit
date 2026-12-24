package markdown

import (
	"bytes"
	"encoding/json"
	"unicode/utf8"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/renderer"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

var live = goldmark.New(
	goldmark.WithParser(parser.NewParser(
		parser.WithBlockParsers(liveParsers()...),
		parser.WithInlineParsers(parser.DefaultInlineParsers()...),
		parser.WithParagraphTransformers(parser.DefaultParagraphTransformers()...),
	)),
	goldmark.WithExtensions(extension.GFM),
	goldmark.WithParserOptions(externalLinks()),
	goldmark.WithRendererOptions(renderer.WithNodeRenderers(util.Prioritized(codeRenderer{live: true}, 100))),
)

// RenderLive renders an answer while it is written. src ends in a mark of one
// character, the page puts the text that arrives next in its place. That text
// is raw Markdown, so a fenced block that is still open carries what the page
// needs to find the code in it (openCode).
func RenderLive(src string) (string, error) {
	var buf bytes.Buffer
	if err := live.Convert([]byte(src), &buf); err != nil {
		return "", err
	}
	return buf.String(), nil
}

// openCode is what @dc/chat-code needs to read the next text of an open block.
// In holds the quotes and list items around the block, the outermost first: 0
// for a quote, the width of its indent for a list item. Line is the last line
// as written, without the mark.
type openCode struct {
	In     []int  `json:"in"`
	Fence  string `json:"fence"`
	Indent int    `json:"indent"`
	Line   string `json:"line"`
}

// liveParsers wraps goldmark's default block parsers instead of adding to them.
// A second list parser beside the default one would break the state they share.
func liveParsers() []util.PrioritizedValue {
	parsers := parser.DefaultBlockParsers()
	for i := range parsers {
		parsers[i].Value = liveParser{parsers[i].Value.(parser.BlockParser)}
	}
	return parsers
}

type liveParser struct{ parser.BlockParser }

// Open keeps the opening fence and its indent, which goldmark drops.
func (p liveParser) Open(parent ast.Node, reader text.Reader, pc parser.Context) (ast.Node, parser.State) {
	node, state := p.BlockParser.Open(parent, reader, pc)
	if block, ok := node.(*ast.FencedCodeBlock); ok {
		line, _ := reader.PeekLine()
		fence := line[pc.BlockIndent():]
		length := len(fence) - len(bytes.TrimLeft(fence, string(fence[:1])))
		block.SetAttributeString("fence", string(fence[:length]))
		block.SetAttributeString("indent", pc.BlockIndent())
	}
	return node, state
}

// Continue keeps a list or a quote around a fenced block open when the last line
// ends before its indent is complete or its ">" is there. The rest arrives with
// the next text, goldmark would end the block without it.
func (p liveParser) Continue(node ast.Node, reader text.Reader, pc parser.Context) parser.State {
	if node.Kind() != ast.KindFencedCodeBlock && pc.LastOpenedBlock().Node.Kind() == ast.KindFencedCodeBlock {
		line, segment := reader.PeekLine()
		width, pos := util.IndentWidth(line, reader.LineOffset())
		_, mark := utf8.DecodeLastRune(reader.Source())
		item, isItem := node.(*ast.ListItem)
		if segment.Stop == len(reader.Source()) && pos == len(line)-mark && (!isItem || width < item.Offset) {
			return parser.Continue | parser.HasChildren
		}
	}
	return p.BlockParser.Continue(node, reader, pc)
}

func openCodeOf(block *ast.FencedCodeBlock, source []byte) ([]byte, bool) {
	lines := block.Lines()
	if lines.Len() == 0 || lines.At(lines.Len()-1).Stop != len(source) {
		return nil, false
	}
	_, mark := utf8.DecodeLastRune(source)
	open := openCode{In: []int{}, Line: string(source[bytes.LastIndexByte(source, '\n')+1 : len(source)-mark])}
	fence, _ := block.AttributeString("fence")
	indent, _ := block.AttributeString("indent")
	open.Fence, _ = fence.(string)
	open.Indent, _ = indent.(int)
	for up := block.Parent(); up != nil; up = up.Parent() {
		switch node := up.(type) {
		case *ast.ListItem:
			open.In = append([]int{node.Offset}, open.In...)
		case *ast.Blockquote:
			open.In = append([]int{0}, open.In...)
		}
	}
	out, err := json.Marshal(open)
	return out, err == nil
}
