package web

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/marein/dev-cockpit/internal/coder"
	"github.com/marein/dev-cockpit/internal/pluginhost"
	"github.com/marein/dev-cockpit/internal/web/render"
)

// handleCtx renders the list column of one area on its own, for the phone's
// sheet: the same partials the pages render, with the same data. The path
// query names the page the sheet opens over, so the terminals column marks
// the current terminal, the create links carry its project and the settings
// column marks the section on screen. The phone's Cockpit sheet (cockpit) and the
// full notification list it opens (news) are areas of their own here, they
// stand where the rail's foot stands on a wide screen.
func (s *Server) handleCtx(c *gin.Context) {
	area := c.Param("area")
	// TODO(v2.0.0): the area was called "assistant" while there was one of
	// them. 308 keeps the method, and a page loaded before the move opens its
	// sheet from the new address.
	if area == "assistant" {
		target := "/ctx/assistants"
		if q := c.Request.URL.RawQuery; q != "" {
			target += "?" + q
		}
		c.Redirect(http.StatusPermanentRedirect, target)
		return
	}
	path := c.Query("path")
	if path == "" {
		path = "/"
	}
	// The triggers' list pulls itself on every change of one, so it takes no
	// page: that would take the flash of the page a change leads to.
	if area == "triggers" {
		at, _, _ := strings.Cut(path, "?")
		c.HTML(http.StatusOK, "ctx_triggers.gohtml", s.globalTriggersCtx(render.Page{}, at, listsAll(c)))
		return
	}
	page := s.page(c, "", area)
	id, name, cleanPath, focus := quicknavContextFromPath(path)
	page.QuickNav = s.buildQuickNav(id, name, cleanPath, focus)
	switch area {
	case "projects":
		s.shells.Invalidate()
		// The docker presence comes along because the count badge wears a
		// compose action of the project, the same way it wears a working
		// session. It is the page's own join, one cache read, no daemon call.
		projects := s.projectsWithRunners()
		c.HTML(http.StatusOK, "ctx_projects.gohtml", render.ProjectsListData{
			Page:          page,
			Projects:      projects,
			Docker:        s.dockerByProject(projects),
			DockerActions: render.DockerButtons(s.composeActions()),
			Examples:      s.projectExampleRows(c, projects),
		})
	case "terminals":
		s.offerTerminalExamples(c, &page)
		c.HTML(http.StatusOK, "ctx_terminals.gohtml", page)
	case "settings":
		c.HTML(http.StatusOK, "ctx_settings.gohtml", render.SettingsCtxData{Page: page, SettingsNav: s.settingsNav(settingsSectionOf(cleanPath))})
	case "docs":
		c.HTML(http.StatusOK, "ctx_docs.gohtml", render.DocsData{Page: page, Topics: render.DocsTopics()})
	case "cockpit":
		active := settingsSectionOf(cleanPath)
		if cleanPath == "/docs" {
			active = "docs"
		}
		if cleanPath == GlobalTriggersPath || strings.HasPrefix(cleanPath, GlobalTriggersPath+"/") {
			active = "triggers"
		}
		for _, p := range pluginhost.Pages(s.plugins.Serves()) {
			if cleanPath == p.URL {
				active = p.Tab
			}
		}
		var co *coder.Manager
		section := ""
		for _, candidate := range s.coders {
			if rest, ok := strings.CutPrefix(cleanPath, s.coderBase(candidate)+"/"); ok {
				co = candidate
				section = strings.SplitN(rest, "/", 2)[0]
			}
		}
		c.HTML(http.StatusOK, "ctx_cockpit.gohtml", render.SettingsCtxData{Page: page, SettingsNav: s.coderSettingsNav(active, co, section)})
	case "news":
		c.HTML(http.StatusOK, "ctx_news.gohtml", page)
	case "assistants":
		c.HTML(http.StatusOK, "ctx_assistant.gohtml", s.assistantCtxData(c, cleanPath, "assistant-sheet-new"))
	default:
		c.Status(http.StatusNotFound)
	}
}

// settingsSectionOf names the settings section a path shows, the way the
// column marks its active row: the first segment after /settings, coders
// folded onto the coder row.
func settingsSectionOf(path string) string {
	if path == settingsOllamaPath || strings.HasPrefix(path, settingsOllamaPath+"/") {
		return "ollama"
	}
	if path == setupPath {
		return "setup"
	}
	rest := strings.TrimPrefix(path, "/settings/")
	if rest == path {
		return ""
	}
	section := strings.SplitN(rest, "/", 2)[0]
	if section == "coders" {
		return "coder"
	}
	return section
}
