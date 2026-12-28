package web

import (
	"cmp"
	"log"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/marein/dev-cockpit/internal/trust"
	"github.com/marein/dev-cockpit/internal/web/render"
)

const (
	settingsTrustPath = "/settings/trust"
	trustLocalRefusal = "Only the user manages trust, in the browser. Ask the user."
)

func (s *Server) handleSettingsTrust(c *gin.Context) {
	if s.trustRefuseLocal(c) {
		return
	}
	// The list's own pull leaves the flash to the page a removal lands on.
	if c.GetHeader(pullHeader) != "" {
		data := s.trustData()
		data.CSRFToken = s.csrfToken(c)
		c.HTML(http.StatusOK, "trust_list.gohtml", data)
		return
	}
	s.renderSettingsTrust(c, http.StatusOK, "")
}

// handleSettingsTrustSave takes one yes back. A yes that is already gone is no
// error.
func (s *Server) handleSettingsTrustSave(c *gin.Context) {
	if s.trustRefuseLocal(c) {
		return
	}
	if c.PostForm("form") != "remove" {
		s.renderSettingsTrust(c, http.StatusBadRequest, "Unknown form.")
		return
	}
	key := c.PostForm("key")
	taken, err := s.trust.Take(c.PostForm("guest"), key)
	if err != nil {
		log.Printf("trust: %v", err)
		s.renderSettingsTrust(c, http.StatusInternalServerError, "The trust could not be removed.")
		return
	}
	if taken {
		s.bus.Publish(rootOfKey(key).event("trust", nil))
	}
	s.redirectWithFlash(c, settingsTrustPath, "Trust removed.", "")
}

func (s *Server) trustRefuseLocal(c *gin.Context) bool {
	if !s.localCall(c) {
		return false
	}
	c.JSON(http.StatusForbidden, gin.H{"error": trustLocalRefusal})
	return true
}

func (s *Server) renderSettingsTrust(c *gin.Context, code int, refusal string) {
	data := s.trustData()
	data.Page, data.SettingsNav, data.Error = s.page(c, "Settings", "settings"), s.settingsNav("trust"), refusal
	c.HTML(code, "settings_trust.gohtml", data)
}

// trustData lists every yes of the owner and of the links that stand. The
// answers of an ended link no longer count, sweepTrust drops them later.
func (s *Server) trustData() render.SettingsTrustData {
	rows := map[string][]render.TrustRow{}
	view := s.trustRows()
	for _, answer := range s.trust.List() {
		rows[answer.Guest] = append(rows[answer.Guest], view(answer))
	}
	for _, of := range rows {
		slices.SortFunc(of, func(a, b render.TrustRow) int {
			return cmp.Or(cmp.Compare(a.Kind, b.Kind), cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)), cmp.Compare(a.Key, b.Key))
		})
	}
	data := render.SettingsTrustData{Owner: rows[""]}
	for _, sh := range s.shares.List() {
		if len(rows[sh.ID]) > 0 {
			data.SharedLinks = append(data.SharedLinks, render.TrustLink{ID: sh.ID, Name: sh.Name, ExpiresAt: machineTime(sh.ExpiresAt), Rows: rows[sh.ID]})
		}
	}
	return data
}

// trustRows reads the assistants once for all rows.
func (s *Server) trustRows() func(trust.Answer) render.TrustRow {
	titles := map[string]string{}
	for _, entry := range s.assistants.List() {
		titles[entry.ID] = assistantEditorName(entry.Title)
	}
	return func(answer trust.Answer) render.TrustRow {
		root := rootOfKey(answer.Key)
		row := render.TrustRow{Guest: answer.Guest, Key: answer.Key, Kind: string(root.Kind), Since: machineTime(answer.Since)}
		switch root.Kind {
		case assistantKind:
			row.Name = "Unknown assistant"
			if title, ok := titles[root.ID]; ok {
				row.Name, row.URL = title, "/assistants/"+url.PathEscape(root.ID)
			}
		case triggerKind:
			row.Name = "Unknown global trigger"
			if trigger, ok := s.assistants.Events().Global(root.ID); ok {
				row.Name, row.URL = s.assistantTriggerSummary(trigger), GlobalTriggersPath+"/"+url.PathEscape(root.ID)
			}
		default:
			row.Name = answer.Key
			if _, err := s.projects.FindByName(answer.Key); err == nil {
				row.URL = "/projects/" + url.PathEscape(answer.Key) + "/editor"
			}
		}
		return row
	}
}
