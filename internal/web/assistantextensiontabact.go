package web

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"net/http"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/gin-gonic/gin"
	"github.com/marein/dev-cockpit/internal/assistant"
	"github.com/marein/dev-cockpit/internal/browserextension"
)

const (
	assistantExtensionTabClickPath      = "/assistants/extension-tabs/click"
	assistantExtensionTabTypePath       = "/assistants/extension-tabs/type"
	assistantExtensionTabPressPath      = "/assistants/extension-tabs/press"
	assistantExtensionTabScreenshotPath = "/assistants/extension-tabs/screenshot"
)

const (
	maxTabSelectorBytes = 1024
	maxTabTypeRunes     = 10000
)

var (
	errTabElementBy = errors.New("Name the element by its number in your last read of the tab or by a CSS selector, not both.")
	errTabEntry     = fmt.Errorf("Name the element by its number in your last read of the tab, from 1 to %d.", maxTabEntries)
	errTabSelector  = fmt.Errorf("A selector has at most %d bytes on one line, without a control or invisible character.", maxTabSelectorBytes)
	errTabText      = fmt.Errorf("Type at most %d characters, line breaks and tabs included, no other control character.", maxTabTypeRunes)
	errTabNoText    = errors.New("Give the text to type, or --clear to empty the field.")
	errTabPicture   = errors.New("The browser's picture is no PNG of at most 32 MB and 8192 pixels a side.")
)

func extensionTabElement(c *gin.Context) (int, string, error) {
	entry, selector := strings.TrimSpace(c.PostForm("entry")), strings.TrimSpace(c.PostForm("selector"))
	if (entry == "") == (selector == "") {
		return 0, "", errTabElementBy
	}
	if entry != "" {
		n, err := strconv.Atoi(entry)
		if err != nil || n < 1 || n > maxTabEntries {
			return 0, "", errTabEntry
		}
		return n, "", nil
	}
	if !extensionTabSelector(selector) {
		return 0, "", errTabSelector
	}
	return 0, selector, nil
}

func extensionTabSelector(selector string) bool {
	return len(selector) <= maxTabSelectorBytes && utf8.ValidString(selector) && strings.IndexFunc(selector, func(r rune) bool { return r != ' ' && (unicode.IsSpace(r) || !unicode.IsGraphic(r)) }) < 0
}

// Free text: every character a user types is taken, only controls no
// keyboard makes are refused.
func extensionTabText(sent string) (string, error) {
	text := strings.ReplaceAll(sent, "\r\n", "\n")
	if !utf8.ValidString(text) || utf8.RuneCountInString(text) > maxTabTypeRunes || strings.IndexFunc(text, func(r rune) bool { return unicode.IsControl(r) && r != '\n' && r != '\t' }) >= 0 {
		return "", errTabText
	}
	return text, nil
}

func (s *Server) extensionTabAct(c *gin.Context, op string, fill func(*browserextension.Command) error) {
	owner, ok := s.extensionTabCaller(c)
	if !ok {
		return
	}
	cmd := browserextension.Command{Op: op, Owner: owner}
	if err := fill(&cmd); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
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
	keys := make([]string, 0, len(cmd.Keys))
	for _, key := range cmd.Keys {
		keys = append(keys, key.String())
	}
	c.JSON(http.StatusOK, gin.H{"text": assistant.ExtensionTabActed(assistant.ExtensionTabAct{
		Op:      op,
		Tab:     tab.ID,
		Element: tabEntryOf(result.Element),
		Covered: tabEntryOf(result.Covered),
		Focus:   tabEntryOf(result.Focus),
		Keys:    strings.Join(keys, ", "),
		Typed:   min(max(result.Typed, 0), utf8.RuneCountInString(cmd.Text)),
		Asked:   utf8.RuneCountInString(cmd.Text),
		Cleared: cmd.Clear,
		URL:     cutSent(result.URL, maxControlURLBytes),
		Title:   cutSent(result.Title, maxTabTitle),
		Loading: result.Loading,
		Quiet:   result.Quiet,
		Gone:    result.Gone,
	})})
}

func tabEntryOf(e *browserextension.PageEntry) *assistant.ExtensionTabEntry {
	if e == nil {
		return nil
	}
	entry := tabEntry(e)
	return &entry
}

func (s *Server) handleAssistantExtensionTabClick(c *gin.Context) {
	s.extensionTabAct(c, browserextension.OpClick, func(cmd *browserextension.Command) error {
		var err error
		cmd.Entry, cmd.Selector, err = extensionTabElement(c)
		return err
	})
}

func (s *Server) handleAssistantExtensionTabType(c *gin.Context) {
	s.extensionTabAct(c, browserextension.OpType, func(cmd *browserextension.Command) error {
		var err error
		if cmd.Entry, cmd.Selector, err = extensionTabElement(c); err != nil {
			return err
		}
		if cmd.Text, err = extensionTabText(c.PostForm("text")); err != nil {
			return err
		}
		cmd.Clear = c.PostForm("clear") == "1"
		if cmd.Text == "" && !cmd.Clear {
			return errTabNoText
		}
		return nil
	})
}

func (s *Server) handleAssistantExtensionTabPress(c *gin.Context) {
	s.extensionTabAct(c, browserextension.OpPress, func(cmd *browserextension.Command) error {
		var err error
		cmd.Keys, err = browserextension.ParseKeys(c.PostFormArray("key"))
		return err
	})
}

// The picture lands in the workspace of the caller that asked, where its
// coder reads files.
func (s *Server) handleAssistantExtensionTabScreenshot(c *gin.Context) {
	owner, ok := s.extensionTabCaller(c)
	if !ok {
		return
	}
	b, tab, ok := s.ownExtensionTab(c, owner)
	if !ok {
		return
	}
	result, ok := s.extensionTabDo(c, b, extensionTabReadWait, browserextension.Command{Op: browserextension.OpScreenshot, Tab: tab.ID, Owner: owner})
	if !ok {
		return
	}
	if _, err := checkPNG(result.Picture); err != nil {
		c.JSON(http.StatusConflict, gin.H{"error": errTabPicture.Error()})
		return
	}
	size, _, err := image.DecodeConfig(bytes.NewReader(result.Picture))
	if err != nil {
		c.JSON(http.StatusConflict, gin.H{"error": errTabPicture.Error()})
		return
	}
	files, workdir := s.workspace.Files(owner), s.workspace.Workdir
	if s.isGlobalTrigger(owner) {
		files, workdir = s.workspace.TriggerFiles(owner), s.workspace.TriggerWorkdir
	}
	if _, err := workdir(owner); err != nil {
		c.JSON(http.StatusConflict, gin.H{"error": err.Error()})
		return
	}
	saved, err := s.workspace.SaveUpload(files.FolderPath(), fmt.Sprintf("browser-tab-%d.png", tab.ID), bytes.NewReader(result.Picture))
	if err != nil {
		c.JSON(http.StatusConflict, gin.H{"error": "The picture could not be saved."})
		return
	}
	c.JSON(http.StatusOK, gin.H{"text": assistant.ExtensionTabPicture(tab.ID, size.Width, size.Height, saved.Path, cutSent(result.URL, maxControlURLBytes), cutSent(result.Title, maxTabTitle))})
}
