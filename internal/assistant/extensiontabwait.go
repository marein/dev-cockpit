package assistant

import (
	"fmt"
	"strings"
	"time"
)

// What an assistant waited for in a tab and whether it came. Text and
// Selector are the assistant's own, one of them is set.
type ExtensionTabWait struct {
	Tab            int
	Text, Selector string
	Gone, Met      bool
	Seconds        int
	Waited         time.Duration
	Element        *ExtensionTabEntry
	URL, Title     string
}

// The assistant's own words come back cut, a refusal stays one short
// sentence.
const maxWaitedFor = 80

func seconds(d time.Duration) string {
	return fmt.Sprintf("%.1f", d.Seconds())
}

func ExtensionTabWaited(w ExtensionTabWait) string {
	return strings.TrimSuffix(fill(plainTemplates, "extension_tab_waited.txt.tmpl", struct {
		Text, Selector, Waited, Element, URL, Title string
		Tab, Seconds                                int
		Gone, Met                                   bool
	}{
		Text: cutRunes(line(w.Text), maxWaitedFor), Selector: cutRunes(line(w.Selector), maxWaitedFor),
		Waited: seconds(w.Waited), Element: ExtensionTabElement(w.Element), URL: line(w.URL), Title: line(w.Title),
		Tab: w.Tab, Seconds: w.Seconds, Gone: w.Gone, Met: w.Met,
	}), "\n")
}

// An entry of a tab's console, or with Mark the page going to another
// address.
type ExtensionTabConsoleEntry struct {
	Mark                                bool
	Level, Kind, Message, Stack, Method string
	URL                                 string
	Status                              int
	At                                  time.Time
}

type ExtensionTabConsole struct {
	Tab        int
	URL, Title string
	Entries    []ExtensionTabConsoleEntry
	Earlier    int
	At         time.Time
}

const (
	maxConsoleMessage   = 500
	maxConsoleStackLine = 200
	maxConsoleStack     = 4
)

type consoleLine struct {
	Time, Text string
	Stack      []string
}

var consoleHeads = map[string]string{"exception": "uncaught error", "rejection": "unhandled rejection", "request": "failed request"}

func (e ExtensionTabConsoleEntry) shown() consoleLine {
	out := consoleLine{Time: "--:--:--"}
	if !e.At.IsZero() {
		out.Time = e.At.UTC().Format("15:04:05")
	}
	if e.Mark {
		out.Text = "went to " + line(e.URL)
		return out
	}
	head := consoleHeads[e.Kind]
	if head == "" {
		head = map[bool]string{true: "warning", false: "error"}[e.Level == "warn"]
	}
	text := cutRunes(line(e.Message), maxConsoleMessage)
	if e.Kind == "request" {
		answer := "failed"
		if e.Status > 0 {
			answer = fmt.Sprint(e.Status)
		}
		text = strings.TrimSpace(e.Method + " " + line(e.URL) + " " + answer + " " + text)
	}
	out.Text = head + ": " + text
	// A browser's stack starts with the error's own words, the line holds
	// them already.
	for i, frame := range strings.Split(strings.ReplaceAll(e.Stack, "\r\n", "\n"), "\n") {
		if frame = cutRunes(line(frame), maxConsoleStackLine); frame == "" || i == 0 && strings.Contains(text, frame) {
			continue
		}
		if len(out.Stack) == maxConsoleStack {
			break
		}
		out.Stack = append(out.Stack, frame)
	}
	return out
}

func ExtensionTabConsoleText(c ExtensionTabConsole) string {
	entries := make([]consoleLine, 0, len(c.Entries))
	for _, one := range c.Entries {
		entries = append(entries, one.shown())
	}
	return fill(plainTemplates, "extension_tab_console.txt.tmpl", struct {
		URL, Title, At string
		Tab, Earlier   int
		Entries        []consoleLine
	}{line(c.URL), line(c.Title), c.At.UTC().Format(time.RFC3339), c.Tab, c.Earlier, entries})
}

// Where a scroll left a tab: Element is what came into view, or the element
// that scrolled by a page when it is not the page itself.
type ExtensionTabScroll struct {
	Tab                      int
	ToElement, Up            bool
	Element                  *ExtensionTabEntry
	Top, Height, View, Moved int
	URL, Title               string
}

func ExtensionTabScrolled(s ExtensionTabScroll) string {
	moved := max(s.Moved, -s.Moved)
	return strings.TrimSuffix(fill(plainTemplates, "extension_tab_scrolled.txt.tmpl", struct {
		Element, URL, Title                 string
		Tab, Top, Height, View, Moved, Rest int
		ToElement, Up, End, Fits            bool
	}{
		Element: ExtensionTabElement(s.Element), URL: line(s.URL), Title: line(s.Title),
		Tab: s.Tab, Top: s.Top, Height: s.Height, View: s.View, Moved: moved, Rest: max(s.Height-s.Top-s.View, 0),
		ToElement: s.ToElement, Up: s.Up, End: s.Top+s.View >= s.Height-1, Fits: s.Height <= s.View+1,
	}), "\n")
}
