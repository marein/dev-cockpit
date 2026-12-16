package filesystem

import (
	"bytes"
	"encoding/xml"
	"errors"
	"io"
	"math"
	"strconv"
	"strings"
	"unicode/utf8"
)

// maxSVG bounds the bytes an SVG is read for its size. A browser draws an SVG
// only when the whole document is well formed, so the size is read only from
// a document checked from its first byte to its last, and a larger one stays
// without a box. Go's tokenizer takes about 5 ms for this much.
const maxSVG = 512 << 10

const svgNamespace = "http://www.w3.org/2000/svg"

// svgSize reads the size an SVG of size bytes is drawn at from the width and
// height of its root element, 0 and 0 where a browser would draw it at any
// other size or not at all: a length in a unit relative to something
// (%, em), a root without the SVG namespace, a style that sets a size, any
// error a browser's XML parser stops at (an undeclared prefix, a repeated
// attribute, an unescaped ampersand, a cut off end, gzip, another encoding
// than UTF-8).
//
// A root that names only a viewBox has a shape and no size. A browser draws
// it as large as the box it stands in, so any size answered here is wrong
// somewhere: a table cell asks for the whole width it names.
func svgSize(r io.ReaderAt, size int64) (width, height int) {
	if size <= 0 || size > maxSVG {
		return 0, 0
	}
	data := make([]byte, size)
	if !readFull(r, data, 0) {
		return 0, 0
	}
	data = bytes.TrimPrefix(data, []byte("\xEF\xBB\xBF"))
	if !utf8.Valid(data) {
		return 0, 0
	}
	root, ok := svgRoot(data)
	if !ok {
		return 0, 0
	}
	attrs := map[string]string{}
	for _, a := range root.Attr {
		if a.Name.Space == "" {
			attrs[a.Name.Local] = a.Value
		}
	}
	if setsSize(attrs["style"]) {
		return 0, 0
	}
	width, height = svgLength(attrs["width"]), svgLength(attrs["height"])
	if width <= 0 || height <= 0 || width > maxSide || height > maxSide {
		return 0, 0
	}
	return width, height
}

// svgRoot tokenizes the whole document and answers its root element, false
// for a document a browser would refuse. Go's decoder checks most of what XML
// asks, the rest is checked here: one root, no text outside it, no prefix
// without a declaration and no attribute twice on an element. A style sheet
// that sets a width or a height answers false as well: Chromium sizes an SVG
// by its attributes alone, a browser that follows the sheet may not.
func svgRoot(data []byte) (xml.StartElement, bool) {
	decoder := xml.NewDecoder(bytes.NewReader(data))
	var root xml.StartElement
	found, depth, sheet := false, 0, 0
	for {
		token, err := decoder.Token()
		if errors.Is(err, io.EOF) {
			return root, found && depth == 0
		}
		if err != nil {
			return root, false
		}
		switch t := token.(type) {
		case xml.StartElement:
			if !svgDeclared(t) {
				return root, false
			}
			if depth == 0 {
				if found || t.Name.Space != svgNamespace || t.Name.Local != "svg" {
					return root, false
				}
				root, found = t.Copy(), true
			}
			if t.Name.Local == "style" && sheet == 0 {
				sheet = depth + 1
			}
			depth++
		case xml.EndElement:
			depth--
			if depth+1 == sheet {
				sheet = 0
			}
		case xml.CharData:
			if depth == 0 && len(bytes.TrimSpace(t)) > 0 || sheet > 0 && setsSize(string(t)) {
				return root, false
			}
		}
	}
}

// svgDeclared says whether every prefix on an element is declared and no
// attribute stands twice.
func svgDeclared(element xml.StartElement) bool {
	if !declaredPrefix(element.Name) {
		return false
	}
	seen := make(map[xml.Name]bool, len(element.Attr))
	for _, a := range element.Attr {
		if !declaredPrefix(a.Name) || seen[a.Name] {
			return false
		}
		seen[a.Name] = true
	}
	return true
}

// Go's decoder leaves an undeclared prefix where the namespace goes, and a
// namespace is a URI, which a prefix can never be.
func declaredPrefix(name xml.Name) bool {
	return name.Space == "" || name.Space == "xmlns" || strings.Contains(name.Space, ":")
}

// setsSize says whether CSS declares a width or a height or a bound of one,
// the properties a browser may take an SVG's size from. A stroke-width is
// not one of them.
func setsSize(css string) bool {
	css = strings.ToLower(css)
	for i := range len(css) {
		if i > 0 && (css[i-1] == '-' || css[i-1] == '_' || css[i-1] >= 'a' && css[i-1] <= 'z' || css[i-1] >= '0' && css[i-1] <= '9') {
			continue
		}
		for _, property := range []string{"width", "height", "min-width", "max-width", "min-height", "max-height"} {
			if strings.HasPrefix(css[i:], property) && strings.HasPrefix(strings.TrimLeft(css[i+len(property):], " \t\r\n"), ":") {
				return true
			}
		}
	}
	return false
}

// The absolute CSS units in pixels: every browser converts them alike, and
// plotting tools write their figures in points.
var svgUnits = map[string]float64{
	"": 1, "px": 1, "in": 96, "cm": 96 / 2.54, "mm": 96 / 25.4, "q": 96 / 101.6, "pt": 96.0 / 72, "pc": 16,
}

// svgLength is a width or height in whole pixels, 0 for a length in any unit
// that is relative to something or that is not a length at all.
func svgLength(value string) int {
	value = strings.ToLower(strings.Trim(value, " \t\r\n"))
	end := cssNumberEnd(value)
	scale, ok := svgUnits[value[end:]]
	if end == 0 || !ok {
		return 0
	}
	number, ok := cssNumber(value[:end])
	if !ok || number <= 0 {
		return 0
	}
	return int(math.Round(math.Min(number*scale, maxSide+1)))
}

// cssNumber reads a number the way CSS writes one, which is stricter than Go:
// "80." or "0x50" are no numbers to a browser.
func cssNumber(value string) (float64, bool) {
	if value == "" || cssNumberEnd(value) != len(value) {
		return 0, false
	}
	number, err := strconv.ParseFloat(value, 64)
	return number, err == nil
}

// cssNumberEnd is where the CSS number at the start of value ends, 0 when it
// does not start with one: a sign, digits with an optional fraction or a
// fraction alone, and an optional exponent.
func cssNumberEnd(value string) int {
	i := 0
	digits := func() int {
		start := i
		for i < len(value) && value[i] >= '0' && value[i] <= '9' {
			i++
		}
		return i - start
	}
	if i < len(value) && (value[i] == '+' || value[i] == '-') {
		i++
	}
	whole := digits()
	if i+1 < len(value) && value[i] == '.' && value[i+1] >= '0' && value[i+1] <= '9' {
		i++
		digits()
	} else if whole == 0 {
		return 0
	}
	if i < len(value) && (value[i] == 'e' || value[i] == 'E') {
		mark := i
		i++
		if i < len(value) && (value[i] == '+' || value[i] == '-') {
			i++
		}
		if digits() == 0 {
			i = mark
		}
	}
	return i
}
