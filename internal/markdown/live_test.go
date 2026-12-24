package markdown

import (
	"encoding/json"
	"html"
	"reflect"
	"strings"
	"testing"
)

const mark = "\u2060"

func openIn(t *testing.T, src string) (openCode, bool) {
	t.Helper()
	out, err := RenderLive(src + mark)
	if err != nil {
		t.Fatal(err)
	}
	_, rest, ok := strings.Cut(out, `data-code-open="`)
	if !ok {
		return openCode{}, false
	}
	value, _, _ := strings.Cut(rest, `"`)
	var open openCode
	if err := json.Unmarshal([]byte(html.UnescapeString(value)), &open); err != nil {
		t.Fatalf("%v in %q", err, out)
	}
	return open, true
}

func TestAnOpenBlockSaysWhatItStandsIn(t *testing.T) {
	for name, tc := range map[string]struct {
		src  string
		want openCode
	}{
		"top level":           {"Words\n\n```go\na\n\"b\" <", openCode{In: []int{}, Fence: "```", Line: `"b" <`}},
		"longer fence":        {"````md\n```\na", openCode{In: []int{}, Fence: "````", Line: "a"}},
		"half closing fence":  {"~~~\na\n~~", openCode{In: []int{}, Fence: "~~~", Line: "~~"}},
		"indented fence":      {"  ```\n  a\n  b", openCode{In: []int{}, Fence: "```", Indent: 2, Line: "  b"}},
		"quote":               {"> ```\n> a\n> b", openCode{In: []int{0}, Fence: "```", Line: "> b"}},
		"list":                {"10. Run:\n\n    ```sh\n    a\n    b", openCode{In: []int{4}, Fence: "```", Line: "    b"}},
		"list, fence first":   {"- ```\n  a", openCode{In: []int{2}, Fence: "```", Line: "  a"}},
		"quote inside a list": {"- Run:\n\n  > ```\n  > a", openCode{In: []int{2, 0}, Fence: "```", Line: "  > a"}},

		"list, before the indent":             {"1. Run:\n\n   ```sh\n   a\n", openCode{In: []int{3}, Fence: "```"}},
		"list, in the indent":                 {"10.  Run:\n\n     ```sh\n     a\n    ", openCode{In: []int{5}, Fence: "```", Line: "    "}},
		"list, after the indent":              {"- ```\n  a\n    ", openCode{In: []int{2}, Fence: "```", Line: "    "}},
		"list, after a blank line":            {"- ```\n  a\n\n", openCode{In: []int{2}, Fence: "```"}},
		"list, before the first line":         {"- ```\n", openCode{In: []int{2}, Fence: "```"}},
		"list in a list, before the indent":   {"- a\n  - ```\n    a\n", openCode{In: []int{2, 2}, Fence: "```"}},
		"list in a list, between the indents": {"- a\n  - ```\n    a\n  ", openCode{In: []int{2, 2}, Fence: "```", Line: "  "}},
		"quote, before the mark":              {"> ```\n> a\n", openCode{In: []int{0}, Fence: "```"}},
		"quote in a quote, between the marks": {"> > ```\n> > a\n> ", openCode{In: []int{0, 0}, Fence: "```", Line: "> "}},
		"quote in a list, before the indent":  {"- Run:\n\n  > ```\n  > a\n", openCode{In: []int{2, 0}, Fence: "```"}},
		"quote in a list, before the mark":    {"- Run:\n\n  > ```\n  > a\n  ", openCode{In: []int{2, 0}, Fence: "```", Line: "  "}},
		"list in a quote, before the mark":    {"> - ```\n>   a\n", openCode{In: []int{0, 2}, Fence: "```"}},
		"list in a quote, between the two":    {"> - ```\n>   a\n>", openCode{In: []int{0, 2}, Fence: "```", Line: ">"}},
	} {
		if got, ok := openIn(t, tc.src); !ok || !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: want %+v, got %+v, %v", name, tc.want, got, ok)
		}
	}
}

func TestOnlyAnOpenBlockIsMarkedOpen(t *testing.T) {
	for _, src := range []string{"```\na\n```\n", "```\na\n```\n\nWords", "> ```\n> a\n\nWords", "Words",
		"- ```\n  a\n  ```\n", "> ```\n> a\n> ```\n", "- ```\n  a\n- b", "- ```\n  a\nb", "> ```\n> a\nb", "- a\n", "> a\n"} {
		if open, ok := openIn(t, src); ok {
			t.Errorf("want nothing open in %q, got %+v", src, open)
		}
	}
	if out, err := RenderLive("```\na\n```\n\n```\nb" + mark); err != nil || strings.Count(out, "data-code-open") != 1 {
		t.Errorf("want one open block, got %q, %v", out, err)
	}
	if out, err := RenderGFM("```\na"); err != nil || strings.Contains(out, "data-code-open") {
		t.Errorf("want no open block in a finished message, got %q, %v", out, err)
	}
}

func TestWithoutAnOpenBlockALiveAnswerRendersLikeAFinishedOne(t *testing.T) {
	for _, src := range []string{
		"Words\n\n- a\n  - b\n\n    more\n- c\n\n1. one\n2. two\n   > q\n   > r\n3. three\n\n> - x\n> - y\n>\n> > z\n\n---\n\n| a | b |\n| - | - |\n| 1 | 2 |\n",
		"10.  x\n\n     ````\n     ```\n     ````\n11.  y\n\n- ```\n  a\n  ```\n- b\n  - c\n\n> ~~~\n> d\n> ~~~\n> e\n",
	} {
		for at := range len(src) {
			got, err := RenderLive(src[:at] + mark)
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(got, "data-code-open") {
				continue
			}
			if want, _ := RenderGFM(src[:at] + mark); got != want {
				t.Errorf("%q: want %q, got %q", src[:at], want, got)
			}
		}
	}
}
