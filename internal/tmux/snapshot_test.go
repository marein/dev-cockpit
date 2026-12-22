package tmux

import "testing"

func TestJoinCaptureKeepsOnlyPaintedSpacesAtTheEnd(t *testing.T) {
	const grey = "\x1b[48;2;40;40;40m"
	for name, tc := range map[string]struct {
		lines []string
		want  string
	}{
		"padding goes":                      {[]string{"abc   ", "   ", "a b "}, "abc\r\n\r\na b"},
		"a panel stays":                     {[]string{"a  " + grey + "  "}, "a  " + grey + "  "},
		"the panel runs into the next line": {[]string{grey + "a ", "b ", "\x1b[49mc "}, grey + "a \r\nb \r\n\x1b[49mc"},
		"padding behind a panel goes":       {[]string{"\x1b[41m \x1b[0m  ", "x "}, "\x1b[41m \x1b[0m\r\nx"},
		"a foreground is no panel":          {[]string{"\x1b[38;2;48;41;42ma  ", "\x1b[38;5;48mb  "}, "\x1b[38;2;48;41;42ma\r\n\x1b[38;5;48mb"},
		"colon and bright forms":            {[]string{"\x1b[48:5:236m ", "\x1b[0;104m ", "\x1b[m "}, "\x1b[48:5:236m \r\n\x1b[0;104m \r\n\x1b[m"},
		"a link is no text":                 {[]string{"\x1b]8;id=a b;http://x/\x1b\\l\x1b]8;;\x1b\\  "}, "\x1b]8;id=a b;http://x/\x1b\\l\x1b]8;;\x1b\\"},
	} {
		var lines [][]byte
		for _, line := range tc.lines {
			lines = append(lines, []byte(line))
		}
		if got := string(joinCapture(lines)); got != tc.want {
			t.Errorf("%s: got %q, want %q", name, got, tc.want)
		}
	}
}
