package tmux

import (
	"bytes"
	"strings"
)

// joinCapture joins the lines of a capture taken with -N and drops the spaces
// at a line's end that carry no background. Without -N tmux drops them all, a
// panel up to the right edge then ends at its last letter, and with it tmux
// pads lines with spaces no program wrote. The colors run on from one line
// into the next, so what stands behind a line's text stays.
func joinCapture(lines [][]byte) []byte {
	var out []byte
	painted := false
	for i, line := range lines {
		if i > 0 {
			out = append(out, "\r\n"...)
		}
		var tail, escapes []byte
		for len(line) > 0 {
			n := 1
			if line[0] == 0x1b {
				n = escapeLen(line)
				painted = paintsBackground(line[:n], painted)
				tail, escapes = append(tail, line[:n]...), append(escapes, line[:n]...)
			} else if line[0] == ' ' && !painted {
				tail = append(tail, ' ')
			} else {
				out = append(append(out, tail...), line[0])
				tail, escapes = nil, nil
			}
			line = line[n:]
		}
		out = append(out, escapes...)
	}
	return out
}

// escapeLen is the length of the CSI, OSC or two byte sequence src starts with.
func escapeLen(src []byte) int {
	if len(src) < 2 {
		return len(src)
	}
	switch src[1] {
	case '[':
		for i := 2; i < len(src); i++ {
			if src[i] >= 0x40 && src[i] <= 0x7e {
				return i + 1
			}
		}
		return len(src)
	case ']':
		if end := bytes.Index(src, []byte("\x1b\\")); end >= 0 {
			return end + 2
		}
		return len(src)
	}
	return 2
}

// paintsBackground reports whether a background is set after the sequence.
func paintsBackground(sequence []byte, painted bool) bool {
	body, sgr := strings.CutPrefix(string(sequence), "\x1b[")
	body, ended := strings.CutSuffix(body, "m")
	if !sgr || !ended {
		return painted
	}
	params := strings.Split(body, ";")
	for i := 0; i < len(params); i++ {
		code, _, _ := strings.Cut(params[i], ":")
		switch code {
		case "", "0", "49":
			painted = false
		case "40", "41", "42", "43", "44", "45", "46", "47", "48",
			"100", "101", "102", "103", "104", "105", "106", "107":
			painted = true
		}
		if (params[i] == "38" || params[i] == "48" || params[i] == "58") && i+1 < len(params) {
			if params[i+1] == "2" {
				i += 4
			} else {
				i += 2
			}
		}
	}
	return painted
}
