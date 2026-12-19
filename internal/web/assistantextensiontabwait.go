package web

import (
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/gin-gonic/gin"
	"github.com/marein/dev-cockpit/internal/assistant"
	"github.com/marein/dev-cockpit/internal/browserextension"
)

const (
	assistantExtensionTabWaitPath    = "/assistants/extension-tabs/wait"
	assistantExtensionTabConsolePath = "/assistants/extension-tabs/console"
	assistantExtensionTabScrollPath  = "/assistants/extension-tabs/scroll"
)

const (
	maxTabWaitRunes      = 1000
	defaultTabWaitSecond = 10
	maxTabWaitSeconds    = 60
	// The wait in line, the load of a page and the cockpit checks on top of
	// the wait itself, below the CLI's actionTimeout.
	extensionTabWaitSlack = 25 * time.Second
	maxTabConsoleEntries  = 100
	maxTabConsoleMessage  = 1000
	maxTabConsoleStack    = 1000
	// What the entries hold together, the console stays below what a coder's
	// tool shows whole.
	maxTabConsoleRunes = 24000
)

var (
	errTabWaitFor     = errors.New("Name what to wait for: a text, or --selector with a CSS selector, not both.")
	errTabWaitText    = fmt.Errorf("Wait for a text of at most %d characters on one line, without a control character.", maxTabWaitRunes)
	errTabWaitSeconds = fmt.Errorf("Wait from 1 to %d seconds.", maxTabWaitSeconds)
	errTabScrollBy    = errors.New("Scroll to an element or by a page, not both.")
	consoleLevels     = map[string]bool{"error": true, "warn": true}
	consoleKinds      = map[string]bool{"console": true, "exception": true, "rejection": true, "request": true}
	consoleMethod     = regexp.MustCompile(`^[A-Z]{1,12}$`)
)

func extensionTabWaitSeconds(sent string) (int, error) {
	if sent = strings.TrimSpace(sent); sent == "" {
		return defaultTabWaitSecond, nil
	}
	n, err := strconv.Atoi(sent)
	if err != nil || n < 1 || n > maxTabWaitSeconds {
		return 0, errTabWaitSeconds
	}
	return n, nil
}

func extensionTabWaitFor(c *gin.Context) (string, string, error) {
	text, selector := strings.TrimSpace(c.PostForm("text")), strings.TrimSpace(c.PostForm("selector"))
	if (text == "") == (selector == "") {
		return "", "", errTabWaitFor
	}
	if selector != "" {
		if !extensionTabSelector(selector) {
			return "", "", errTabSelector
		}
		return "", selector, nil
	}
	if !utf8.ValidString(text) || utf8.RuneCountInString(text) > maxTabWaitRunes || strings.IndexFunc(text, unicode.IsControl) >= 0 {
		return "", "", errTabWaitText
	}
	return text, "", nil
}

// A wait that did not see what it looked for is a failure, its sentence says
// what did not happen.
func (s *Server) handleAssistantExtensionTabWait(c *gin.Context) {
	owner, ok := s.extensionTabCaller(c)
	if !ok {
		return
	}
	text, selector, err := extensionTabWaitFor(c)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	seconds, err := extensionTabWaitSeconds(c.PostForm("timeout"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	gone := c.PostForm("gone") == "1"
	b, tab, ok := s.ownExtensionTab(c, owner)
	if !ok {
		return
	}
	cmd := browserextension.Command{Op: browserextension.OpWait, Tab: tab.ID, Owner: owner, Text: text, Selector: selector, Gone: gone, Wait: seconds * 1000}
	result, ok := s.extensionTabDo(c, b, time.Duration(seconds)*time.Second+extensionTabWaitSlack, cmd)
	if !ok {
		return
	}
	said := assistant.ExtensionTabWaited(assistant.ExtensionTabWait{
		Tab: tab.ID, Text: text, Selector: selector, Gone: gone, Seconds: seconds,
		Met: result.Met, Waited: time.Duration(min(max(result.Waited, 0), seconds*1000)) * time.Millisecond,
		Element: tabEntryOf(result.Element), URL: cutSent(result.URL, maxControlURLBytes), Title: cutSent(result.Title, maxTabTitle),
	})
	if !result.Met {
		c.JSON(http.StatusConflict, gin.H{"error": said})
		return
	}
	c.JSON(http.StatusOK, gin.H{"text": said})
}

func (s *Server) handleAssistantExtensionTabConsole(c *gin.Context) {
	owner, ok := s.extensionTabCaller(c)
	if !ok {
		return
	}
	b, tab, ok := s.ownExtensionTab(c, owner)
	if !ok {
		return
	}
	result, ok := s.extensionTabDo(c, b, extensionTabReadWait, browserextension.Command{Op: browserextension.OpConsole, Tab: tab.ID, Owner: owner})
	if !ok {
		return
	}
	c.JSON(http.StatusOK, gin.H{"text": assistant.ExtensionTabConsoleText(extensionTabConsole(tab.ID, result, time.Now()))})
}

// The newest entries that fit the bounds, the older ones counted.
func extensionTabConsole(tab int, r browserextension.Result, at time.Time) assistant.ExtensionTabConsole {
	out := assistant.ExtensionTabConsole{Tab: tab, URL: cutSent(r.URL, maxControlURLBytes), Title: cutSent(r.Title, maxTabTitle), Earlier: max(r.Earlier, 0), At: at}
	entries := r.Console
	if len(entries) > maxTabConsoleEntries {
		out.Earlier += len(entries) - maxTabConsoleEntries
		entries = entries[len(entries)-maxTabConsoleEntries:]
	}
	budget := maxTabConsoleRunes
	kept := make([]assistant.ExtensionTabConsoleEntry, 0, len(entries))
	for i := len(entries) - 1; i >= 0; i-- {
		one, ok := consoleEntry(entries[i])
		if !ok {
			continue
		}
		size := utf8.RuneCountInString(one.Message) + utf8.RuneCountInString(one.Stack) + utf8.RuneCountInString(one.URL)
		if size > budget {
			out.Earlier += i + 1
			break
		}
		budget -= size
		kept = append(kept, one)
	}
	for i, j := 0, len(kept)-1; i < j; i, j = i+1, j-1 {
		kept[i], kept[j] = kept[j], kept[i]
	}
	out.Entries = kept
	return out
}

func consoleEntry(e browserextension.ConsoleEntry) (assistant.ExtensionTabConsoleEntry, bool) {
	at := time.Time{}
	if e.Time > 0 && e.Time < 1e14 {
		at = time.UnixMilli(e.Time)
	}
	if e.Mark {
		return assistant.ExtensionTabConsoleEntry{Mark: true, URL: cutSent(e.URL, maxControlURLBytes), At: at}, true
	}
	if !consoleLevels[e.Level] || !consoleKinds[e.Kind] {
		return assistant.ExtensionTabConsoleEntry{}, false
	}
	one := assistant.ExtensionTabConsoleEntry{Level: e.Level, Kind: e.Kind, Message: cutSent(e.Message, maxTabConsoleMessage), Stack: cutSent(e.Stack, maxTabConsoleStack), At: at}
	if e.Kind == "request" {
		one.Method, one.URL, one.Status = "GET", cutSent(e.URL, maxControlURLBytes), min(max(e.Status, 0), 999)
		if consoleMethod.MatchString(e.Method) {
			one.Method = e.Method
		}
	}
	return one, true
}

func (s *Server) handleAssistantExtensionTabScroll(c *gin.Context) {
	owner, ok := s.extensionTabCaller(c)
	if !ok {
		return
	}
	cmd := browserextension.Command{Op: browserextension.OpScroll, Owner: owner, Up: c.PostForm("up") == "1"}
	if strings.TrimSpace(c.PostForm("entry")) != "" || strings.TrimSpace(c.PostForm("selector")) != "" {
		var err error
		if cmd.Entry, cmd.Selector, err = extensionTabElement(c); err == nil && cmd.Up {
			err = errTabScrollBy
		}
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
	}
	b, tab, ok := s.ownExtensionTab(c, owner)
	if !ok {
		return
	}
	cmd.Tab = tab.ID
	result, ok := s.extensionTabDo(c, b, extensionTabReadWait, cmd)
	if !ok {
		return
	}
	scrolled := assistant.ExtensionTabScroll{Tab: tab.ID, ToElement: cmd.Entry != 0 || cmd.Selector != "", Up: cmd.Up, Element: tabEntryOf(result.Element), URL: cutSent(result.URL, maxControlURLBytes), Title: cutSent(result.Title, maxTabTitle)}
	if r := result.Scroll; r != nil {
		scrolled.Top, scrolled.Height, scrolled.View, scrolled.Moved = max(r.Top, 0), max(r.Height, 0), max(r.View, 0), r.Moved
	}
	c.JSON(http.StatusOK, gin.H{"text": assistant.ExtensionTabScrolled(scrolled)})
}
