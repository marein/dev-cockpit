package assistant

import (
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/marein/dev-cockpit/internal/plaintext"
)

type ExtensionTabPage struct {
	Tab     int
	URL     string
	Title   string
	Text    string
	Entries []ExtensionTabEntry
	Cut     bool
	At      time.Time
}

// An element of a page as the extension names it. Filled is set for a
// password field alone, whose value never comes along.
type ExtensionTabEntry struct {
	Kind     string
	Name     string
	Href     string
	Value    string
	Checked  bool
	Disabled bool
	Filled   *bool
}

const maxEntryName = 80

var entryKind = regexp.MustCompile(`^[a-z][a-z0-9 -]{0,39}$`)

// The kind is a word the extension sets from the element's tag, type or
// role, a page names an element with a custom tag.
func (e ExtensionTabEntry) kind() string {
	if entryKind.MatchString(e.Kind) {
		return e.Kind
	}
	return "element"
}

func (e ExtensionTabEntry) state() string {
	var states []string
	if e.Checked {
		states = append(states, "checked")
	}
	if e.Filled != nil {
		states = append(states, map[bool]string{true: "filled", false: "empty"}[*e.Filled])
	}
	if e.Disabled {
		states = append(states, "disabled")
	}
	return strings.Join(states, ", ")
}

// A one line value joins its lines, so a page cannot forge the reading's own
// lines.
func line(s string) string { return plaintext.Visible(oneLine(s)) }

func cutRunes(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n-1]) + "…"
}

// ExtensionTabElement names an element in one line: its kind and, in quotes,
// what it shows.
func ExtensionTabElement(e *ExtensionTabEntry) string {
	if e == nil {
		return ""
	}
	name := cutRunes(line(e.Name), maxEntryName)
	if name == "" && e.kind() == "page" {
		return "the page"
	}
	if name == "" {
		return e.kind()
	}
	return e.kind() + ` "` + name + `"`
}

type entryLine struct {
	N                              int
	Kind, Name, Value, State, Href string
}

func ExtensionTabPageText(p ExtensionTabPage) string {
	entries := make([]entryLine, 0, len(p.Entries))
	for i, one := range p.Entries {
		entries = append(entries, entryLine{N: i + 1, Kind: one.kind(), Name: line(one.Name), Value: line(one.Value), State: one.state(), Href: line(one.Href)})
	}
	return fill(plainTemplates, "extension_tab_page.txt.tmpl", struct {
		URL, Title, Text, At string
		Tab                  int
		Cut                  bool
		Entries              []entryLine
	}{
		URL:     line(p.URL),
		Title:   line(p.Title),
		Text:    pageText(p.Text),
		At:      p.At.UTC().Format(time.RFC3339),
		Tab:     p.Tab,
		Cut:     p.Cut,
		Entries: entries,
	})
}

func pageText(s string) string {
	s = strings.Map(func(r rune) rune {
		if r != '\n' && r != '\t' && unicode.IsSpace(r) {
			return ' '
		}
		return r
	}, strings.ReplaceAll(s, "\r\n", "\n"))
	lines := strings.Split(s, "\n")
	for i, line := range lines {
		lines[i] = plaintext.Visible(strings.TrimRight(line, " \t"))
	}
	return strings.TrimSpace(strings.Join(lines, "\n"))
}

func ExtensionTabOpened(url, title string, tab int, browser string) string {
	return strings.TrimSuffix(fill(plainTemplates, "extension_tab_opened.txt.tmpl", struct {
		URL, Title, Browser string
		Tab                 int
	}{line(url), line(title), line(browser), tab}), "\n")
}

// What a click, a type or keys reached and where the tab stands after.
type ExtensionTabAct struct {
	Op                      string
	Tab                     int
	Element, Covered, Focus *ExtensionTabEntry
	Keys                    string
	Typed, Asked            int
	Cleared                 bool
	URL, Title              string
	Loading, Quiet, Gone    bool
}

func ExtensionTabActed(a ExtensionTabAct) string {
	return strings.TrimSuffix(fill(plainTemplates, "extension_tab_acted.txt.tmpl", struct {
		Op, Element, Covered, Focus, Keys, URL, Title string
		Tab, Typed, Asked                             int
		Cleared, Loading, Quiet, Gone                 bool
	}{
		Op: a.Op, Element: ExtensionTabElement(a.Element), Covered: ExtensionTabElement(a.Covered), Focus: ExtensionTabElement(a.Focus),
		Keys: a.Keys, URL: line(a.URL), Title: line(a.Title),
		Tab: a.Tab, Typed: a.Typed, Asked: a.Asked,
		Cleared: a.Cleared, Loading: a.Loading, Quiet: a.Quiet, Gone: a.Gone,
	}), "\n")
}

func ExtensionTabPicture(tab, width, height int, path, url, title string) string {
	return strings.TrimSuffix(fill(plainTemplates, "extension_tab_picture.txt.tmpl", struct {
		Path, URL, Title   string
		Tab, Width, Height int
	}{line(path), line(url), line(title), tab, width, height}), "\n")
}

// A tab of the asking assistant. A tab on a page of the cockpit, or of a
// server that did not tell, has no title.
type ExtensionTabShown struct {
	ID               int
	URL, Title       string
	Cockpit, Loading bool
}

func ExtensionTabList(browser string, tabs []ExtensionTabShown) string {
	for i := range tabs {
		tabs[i].URL, tabs[i].Title = line(tabs[i].URL), line(tabs[i].Title)
	}
	return strings.TrimSuffix(fill(plainTemplates, "extension_tab_list.txt.tmpl", struct {
		Browser string
		Tabs    []ExtensionTabShown
	}{line(browser), tabs}), "\n")
}

func ExtensionTabClosed(tab, next int) string {
	return strings.TrimSuffix(fill(plainTemplates, "extension_tab_closed.txt.tmpl", struct{ Tab, Next int }{tab, next}), "\n")
}
