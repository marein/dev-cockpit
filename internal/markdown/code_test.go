package markdown

import (
	"html"
	"strings"
	"testing"
)

func codeInBox(t *testing.T, out string) string {
	t.Helper()
	_, rest, ok := strings.Cut(out, "<code")
	if !ok {
		t.Fatalf("want a code block in %q", out)
	}
	_, rest, _ = strings.Cut(rest, ">")
	code, _, ok := strings.Cut(rest, "</code>"+codeCopy+"</pre>")
	if !ok {
		t.Fatalf("want the button right behind the code in %q", out)
	}
	return html.UnescapeString(code)
}

func TestAFencedBlockCarriesItsCopyButtonOutsideItsCode(t *testing.T) {
	code := "func main() {\n\tif a < b && c != \"x\" {\n\n\t\t  fmt.Println('&amp;')\n\t}\n}\n\n"
	for name, src := range map[string]string{
		"top level": "```go\n" + code + "```\n",
		"tildes":    "~~~\n" + code + "~~~\n",
	} {
		out, err := RenderGFM(src)
		if err != nil {
			t.Fatal(err)
		}
		if got := codeInBox(t, out); got != code {
			t.Fatalf("%s: want the code as written, got %q", name, got)
		}
		media, _, err := RenderGFMWithMediaAround(src, func(string) (Media, bool) { return Media{}, false }, -1)
		if err != nil || media != out {
			t.Fatalf("%s: want the finished message to read like the streamed one, got %q, %v", name, media, err)
		}
	}
}

func TestABlockInAListOrAQuoteKeepsItsTabs(t *testing.T) {
	for name, src := range map[string]string{
		"list":  "1. Run:\n\n   ```sh\n   if true; then\n   \techo hi\n   fi\n   ```\n",
		"quote": "> ```sh\n> if true; then\n> \techo hi\n> fi\n> ```\n",
	} {
		out, err := RenderGFM(src)
		if err != nil {
			t.Fatal(err)
		}
		if got := codeInBox(t, out); got != "if true; then\n\techo hi\nfi\n" {
			t.Fatalf("%s: got %q", name, got)
		}
	}
}

func TestOnlyAFencedBlockWithCodeHasTheButton(t *testing.T) {
	for _, src := range []string{"Run `go test` now.", "    indented\n", "```go\n```\n"} {
		if out, err := RenderGFM(src); err != nil || strings.Contains(out, "data-code-copy") {
			t.Fatalf("want no button for %q, got %q, %v", src, out, err)
		}
	}
	if out, err := RenderPreview("```go\nx\n```\n"); err != nil || strings.Contains(out, "data-code-copy") {
		t.Fatalf("want no button in the editor's preview, got %q, %v", out, err)
	}
}

func TestTheButtonReachesNoOtherReadingOfAMessage(t *testing.T) {
	src := "Before\n\n```go\nx := 1\n```\n"
	for name, got := range map[string]string{"plain": Plain(src), "speech": Speech(src)} {
		if strings.Contains(got, "Copy") || strings.Contains(got, "button") {
			t.Fatalf("%s carries the button: %q", name, got)
		}
	}
}
