package web

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"time"
	"unicode/utf8"

	"github.com/gin-gonic/gin"
	"github.com/marein/dev-cockpit/internal/assistant"
	"github.com/marein/dev-cockpit/internal/browserextension"
)

const browserExtensionControlPath = browserExtensionAPIPath + "/control"

const (
	maxControlTabs        = 100
	maxControlURLBytes    = 8 << 10
	maxControlAnswerBytes = 2 << 20
)

func (s *Server) registerBrowserExtensionControlRoutes(r *gin.Engine) {
	g := r.Group(browserExtensionControlPath, s.openBrowserExtension(browserextension.KindControl))
	g.GET("", s.handleBrowserExtensionControl)
	g.POST("/poll", s.handleBrowserExtensionControlPoll)
	g.POST("/tabs", s.handleBrowserExtensionControlTabs)
	g.POST("/answer", s.handleBrowserExtensionControlAnswer)
	g.GET("/waits", s.handleBrowserExtensionControlWaits)
	g.POST("/off", s.handleBrowserExtensionControlOff)
}

func (s *Server) handleBrowserExtensionControl(c *gin.Context) {
	token := browserExtensionTokenOf(c)
	c.JSON(http.StatusOK, gin.H{"name": token.Name, "expires": machineTime(token.ExpiresAt)})
}

func controlTabs(raw string) ([]browserextension.Tab, bool) {
	if raw == "" {
		return nil, true
	}
	var tabs []browserextension.Tab
	if len(raw) > maxControlTabs*(maxControlURLBytes+128) || json.Unmarshal([]byte(raw), &tabs) != nil || len(tabs) > maxControlTabs {
		return nil, false
	}
	for _, tab := range tabs {
		if tab.ID <= 0 || len(tab.URL) > maxControlURLBytes || !utf8.ValidString(tab.URL) || (tab.Owner != "" && !assistant.ValidID(tab.Owner)) {
			return nil, false
		}
	}
	return tabs, true
}

const errControlTabs = "The tabs are not a valid list."

// on is when the user switched Control on in that browser, in Unix
// milliseconds: the browser switched on last acts.
func (s *Server) handleBrowserExtensionControlPoll(c *gin.Context) {
	tabs, ok := controlTabs(c.PostForm("tabs"))
	if !ok {
		c.JSON(http.StatusBadRequest, gin.H{"error": errControlTabs})
		return
	}
	var on time.Time
	if ms, err := strconv.ParseInt(c.PostForm("on"), 10, 64); err == nil && ms > 0 {
		on = time.UnixMilli(ms)
	}
	cmd, got, err := s.browserExtensionControl.Poll(c.Request.Context(), browserExtensionTokenOf(c), on, tabs)
	switch {
	case errors.Is(err, browserextension.ErrExpired):
		refuseBrowserExtensionToken(c, browserExtensionControlExpired)
	case err != nil:
		c.JSON(http.StatusGone, gin.H{"error": "Control went off for this browser."})
	case got:
		c.JSON(http.StatusOK, gin.H{"command": cmd})
	default:
		c.JSON(http.StatusOK, gin.H{"command": nil})
	}
}

func (s *Server) handleBrowserExtensionControlTabs(c *gin.Context) {
	tabs, ok := controlTabs(c.PostForm("tabs"))
	if !ok {
		c.JSON(http.StatusBadRequest, gin.H{"error": errControlTabs})
		return
	}
	s.browserExtensionControl.SetTabs(browserExtensionTokenOf(c).ID, tabs)
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

// A screenshot's answer carries its picture, the command that asked checks
// it.
func (s *Server) handleBrowserExtensionControlAnswer(c *gin.Context) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxControlAnswerBytes+maxBrowserExtensionPictureBytes+64<<10)
	var result browserextension.Result
	raw := c.PostForm("result")
	if raw == "" || len(raw) > maxControlAnswerBytes || json.Unmarshal([]byte(raw), &result) != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "The answer is not a valid result."})
		return
	}
	if header, err := c.FormFile("picture"); err == nil {
		src, err := header.Open()
		if err != nil || header.Size > maxBrowserExtensionPictureBytes {
			c.JSON(http.StatusBadRequest, gin.H{"error": errTabPicture.Error()})
			return
		}
		result.Picture, err = io.ReadAll(io.LimitReader(src, maxBrowserExtensionPictureBytes+1))
		_ = src.Close()
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": errTabPicture.Error()})
			return
		}
	}
	if !s.browserExtensionControl.Answer(browserExtensionTokenOf(c).ID, c.PostForm("id"), result) {
		c.JSON(http.StatusGone, gin.H{"error": "Nothing waits for that answer any more."})
		return
	}
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

func (s *Server) handleBrowserExtensionControlWaits(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{"waits": s.browserExtensionControl.Waits(browserExtensionTokenOf(c).ID, c.Query("id"))})
}

func (s *Server) handleBrowserExtensionControlOff(c *gin.Context) {
	s.browserExtensionControl.Off(browserExtensionTokenOf(c).ID)
	c.JSON(http.StatusOK, gin.H{"ok": true})
}
