package web

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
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
	assistantExtensionTabOpenPath  = "/assistants/extension-tabs/open"
	assistantExtensionTabReadPath  = "/assistants/extension-tabs/read"
	assistantExtensionTabListPath  = "/assistants/extension-tabs/list"
	assistantExtensionTabClosePath = "/assistants/extension-tabs/close"
)

// A command's wait in line and a page's load count. The CLI gives up after
// its actionTimeout, so these stay below it.
const (
	extensionTabOpenWait = 75 * time.Second
	extensionTabReadWait = 45 * time.Second
)

// The extension keeps to these too, the cockpit does not trust it. A reading
// stays below what a coder's tool shows whole.
const (
	maxTabTextRunes  = 24000
	maxTabEntries    = 300
	maxTabEntryBytes = 1024
	maxTabTitle      = 500
)

const extensionTabLocalRefusal = "Only an assistant drives the browser extension, over the local API."

func (s *Server) extensionTabCaller(c *gin.Context) (string, bool) {
	if !s.localCall(c) {
		c.JSON(http.StatusForbidden, gin.H{"error": extensionTabLocalRefusal})
		return "", false
	}
	owner, err := s.assistantCaller(c)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return "", false
	}
	return owner, true
}

func extensionTabAddress(sent string) (string, error) {
	sent = strings.TrimSpace(sent)
	refused := fmt.Errorf("Open an http or https address of at most %d bytes, without a login, space, control or invisible character in it.", maxControlURLBytes)
	if sent == "" || len(sent) > maxControlURLBytes || !utf8.ValidString(sent) || strings.IndexFunc(sent, func(r rune) bool { return unicode.IsSpace(r) || !unicode.IsGraphic(r) }) >= 0 {
		return "", refused
	}
	u, err := url.Parse(sent)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil || len(u.String()) > maxControlURLBytes {
		return "", refused
	}
	return u.String(), nil
}

// Looked up at the moment of the command: the browser switched on last acts.
func (s *Server) actingBrowser(c *gin.Context) (browserextension.Browser, bool) {
	b, ok := s.browserExtensionControl.Acting()
	if !ok {
		c.JSON(http.StatusConflict, gin.H{"error": browserextension.ErrNotConnected.Error()})
	}
	return b, ok
}

// The token is read from the store, the connection holds the one of its last
// poll.
func (s *Server) controlStands(b browserextension.Browser) error {
	_, err := s.browserExtensionTokens.Control(b.TokenID)
	switch {
	case errors.Is(err, browserextension.ErrExpired):
		return fmt.Errorf("The control token of the browser %s expired. Ask the user to make a new one in Settings › Browser.", b.Name)
	case err != nil:
		return fmt.Errorf("The control token of the browser %s was revoked. Ask the user to make a new one in Settings › Browser.", b.Name)
	}
	return nil
}

func (s *Server) extensionTabDo(c *gin.Context, b browserextension.Browser, wait time.Duration, cmd browserextension.Command) (browserextension.Result, bool) {
	if err := s.controlStands(b); err != nil {
		c.JSON(http.StatusConflict, gin.H{"error": err.Error()})
		return browserextension.Result{}, false
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), wait)
	defer cancel()
	result, err := s.browserExtensionControl.Do(ctx, b.TokenID, cmd)
	switch {
	case errors.Is(err, browserextension.ErrNoAnswer):
		c.JSON(http.StatusGatewayTimeout, gin.H{"error": fmt.Sprintf("The browser %s did not answer within %d seconds.", b.Name, int(wait/time.Second))})
		return browserextension.Result{}, false
	case errors.Is(err, browserextension.ErrOff):
		if gone := s.controlStands(b); gone != nil {
			err = gone
		} else {
			err = fmt.Errorf("The browser %s switched Control off before it answered.", b.Name)
		}
		c.JSON(http.StatusConflict, gin.H{"error": err.Error()})
		return browserextension.Result{}, false
	case err != nil:
		c.JSON(http.StatusConflict, gin.H{"error": err.Error()})
		return browserextension.Result{}, false
	case result.Error != "":
		c.JSON(http.StatusConflict, gin.H{"error": cutSent(result.Error, maxBrowserExtensionRefusal)})
		return browserextension.Result{}, false
	}
	return result, true
}

func (s *Server) handleAssistantExtensionTabOpen(c *gin.Context) {
	owner, ok := s.extensionTabCaller(c)
	if !ok {
		return
	}
	address, err := extensionTabAddress(c.PostForm("url"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	b, ok := s.actingBrowser(c)
	if !ok {
		return
	}
	result, ok := s.extensionTabDo(c, b, extensionTabOpenWait, browserextension.Command{Op: browserextension.OpOpen, URL: address, Owner: owner})
	if !ok {
		return
	}
	c.JSON(http.StatusOK, gin.H{"text": assistant.ExtensionTabOpened(cutSent(result.URL, maxControlURLBytes), cutSent(result.Title, maxTabTitle), result.Tab, b.Name)})
}

func assistantTabs(b browserextension.Browser, owner string) []browserextension.Tab {
	var own []browserextension.Tab
	for _, one := range b.Tabs {
		if one.Owner == owner {
			own = append(own, one)
		}
	}
	return own
}

func noOwnTab(b browserextension.Browser) string {
	return fmt.Sprintf("You have no tab open in the browser %s. Open one with extension-tab-open.", b.Name)
}

// A tab answers the assistant it was opened for alone. Without a number the
// one it opened last acts, the browser reports its tabs in the order they
// were opened.
func (s *Server) ownExtensionTab(c *gin.Context, owner string) (browserextension.Browser, browserextension.Tab, bool) {
	sent := strings.TrimSpace(c.PostForm("tab"))
	tab, err := strconv.Atoi(sent)
	if sent != "" && (err != nil || tab <= 0) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Name the tab by the number extension-tab-open printed, or leave it out for the one you opened last."})
		return browserextension.Browser{}, browserextension.Tab{}, false
	}
	b, ok := s.actingBrowser(c)
	if !ok {
		return browserextension.Browser{}, browserextension.Tab{}, false
	}
	own := assistantTabs(b, owner)
	if sent == "" && len(own) > 0 {
		return b, own[len(own)-1], true
	}
	if sent == "" {
		c.JSON(http.StatusNotFound, gin.H{"error": noOwnTab(b)})
		return browserextension.Browser{}, browserextension.Tab{}, false
	}
	for _, one := range own {
		if one.ID == tab {
			return b, one, true
		}
	}
	c.JSON(http.StatusNotFound, gin.H{"error": fmt.Sprintf("The browser %s has no tab %d that extension-tab-open opened for you, or it was closed.", b.Name, tab)})
	return browserextension.Browser{}, browserextension.Tab{}, false
}

func (s *Server) handleAssistantExtensionTabList(c *gin.Context) {
	owner, ok := s.extensionTabCaller(c)
	if !ok {
		return
	}
	b, ok := s.actingBrowser(c)
	if !ok {
		return
	}
	result, ok := s.extensionTabDo(c, b, extensionTabReadWait, browserextension.Command{Op: browserextension.OpTabs, Owner: owner})
	if !ok {
		return
	}
	var tabs []assistant.ExtensionTabShown
	for _, one := range result.Tabs {
		if one.Owner != owner || one.ID <= 0 || len(tabs) >= maxControlTabs {
			continue
		}
		tabs = append(tabs, assistant.ExtensionTabShown{ID: one.ID, URL: cutSent(one.URL, maxControlURLBytes), Title: cutSent(one.Title, maxTabTitle), Cockpit: one.Cockpit, Loading: one.Loading})
	}
	c.JSON(http.StatusOK, gin.H{"text": assistant.ExtensionTabList(b.Name, tabs)})
}

func (s *Server) handleAssistantExtensionTabClose(c *gin.Context) {
	owner, ok := s.extensionTabCaller(c)
	if !ok {
		return
	}
	b, tab, ok := s.ownExtensionTab(c, owner)
	if !ok {
		return
	}
	if _, ok := s.extensionTabDo(c, b, extensionTabReadWait, browserextension.Command{Op: browserextension.OpClose, Tab: tab.ID, Owner: owner}); !ok {
		return
	}
	next := 0
	for _, one := range assistantTabs(b, owner) {
		if one.ID != tab.ID {
			next = one.ID
		}
	}
	c.JSON(http.StatusOK, gin.H{"text": assistant.ExtensionTabClosed(tab.ID, next)})
}

func (s *Server) handleAssistantExtensionTabRead(c *gin.Context) {
	owner, ok := s.extensionTabCaller(c)
	if !ok {
		return
	}
	b, tab, ok := s.ownExtensionTab(c, owner)
	if !ok {
		return
	}
	result, ok := s.extensionTabDo(c, b, extensionTabReadWait, browserextension.Command{Op: browserextension.OpRead, Tab: tab.ID, Owner: owner})
	if !ok {
		return
	}
	c.JSON(http.StatusOK, gin.H{"text": assistant.ExtensionTabPageText(extensionTabPage(tab.ID, result, time.Now()))})
}

func extensionTabPage(tab int, r browserextension.Result, at time.Time) assistant.ExtensionTabPage {
	page := assistant.ExtensionTabPage{Tab: tab, URL: cutSent(r.URL, maxControlURLBytes), Title: cutSent(r.Title, maxTabTitle), Text: r.Text, Cut: r.Cut, At: at}
	if utf8.RuneCountInString(page.Text) > maxTabTextRunes {
		page.Text, page.Cut = string([]rune(page.Text)[:maxTabTextRunes]), true
	}
	entries := r.Entries
	if len(entries) > maxTabEntries {
		entries, page.Cut = entries[:maxTabEntries], true
	}
	for _, one := range entries {
		page.Entries = append(page.Entries, tabEntry(&one))
	}
	return page
}

func tabEntry(e *browserextension.PageEntry) assistant.ExtensionTabEntry {
	return assistant.ExtensionTabEntry{
		Kind:     cutSent(e.Kind, 40),
		Name:     cutSent(e.Name, maxTabEntryBytes),
		Href:     cutSent(e.Href, maxControlURLBytes),
		Value:    cutSent(e.Value, maxTabEntryBytes),
		Checked:  e.Checked,
		Disabled: e.Disabled,
		Filled:   e.Filled,
	}
}
