package markdown

import (
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/renderer"
	"github.com/yuin/goldmark/renderer/html"
	"github.com/yuin/goldmark/util"
)

// codeCopy is the button in a fenced code block that copies its code
// (@dc/chat-code). It has no text, so nothing of it reaches a quote or a copy
// of the message.
const codeCopy = `<button type="button" class="dc-code-copy" title="Copy code" aria-label="Copy code" data-code-copy><i class="ti ti-copy" aria-hidden="true"></i></button>`

func codeCopies() goldmark.Option {
	return goldmark.WithRendererOptions(renderer.WithNodeRenderers(util.Prioritized(codeRenderer{}, 100)))
}

type codeRenderer struct{ live bool }

func (r codeRenderer) RegisterFuncs(reg renderer.NodeRendererFuncRegisterer) {
	reg.Register(ast.KindFencedCodeBlock, r.render)
}

func (r codeRenderer) render(w util.BufWriter, source []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
	if !entering {
		return ast.WalkContinue, nil
	}
	block := node.(*ast.FencedCodeBlock)
	_, _ = w.WriteString(`<pre class="dc-code"`)
	if r.live {
		if open, ok := openCodeOf(block, source); ok {
			_, _ = w.WriteString(` data-code-open="`)
			_, _ = w.Write(util.EscapeHTML(open))
			_ = w.WriteByte('"')
		}
	}
	_, _ = w.WriteString(`><code`)
	if language := block.Language(source); language != nil {
		_, _ = w.WriteString(` class="language-`)
		html.DefaultWriter.Write(w, language)
		_ = w.WriteByte('"')
	}
	_ = w.WriteByte('>')
	lines := block.Lines()
	for i := 0; i < lines.Len(); i++ {
		line := lines.At(i)
		html.DefaultWriter.RawWrite(w, line.Value(source))
	}
	_, _ = w.WriteString("</code>")
	if lines.Len() > 0 {
		_, _ = w.WriteString(codeCopy)
	}
	_, _ = w.WriteString("</pre>\n")
	return ast.WalkContinue, nil
}
