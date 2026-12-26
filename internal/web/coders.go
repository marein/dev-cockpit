package web

import (
	"errors"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/marein/dev-cockpit/internal/coder"
	"github.com/marein/dev-cockpit/internal/ollama"
	"github.com/marein/dev-cockpit/internal/web/render"
)

func (s *Server) multiCoder() bool { return len(s.coders) > 1 }

func (s *Server) coderIDs() []string {
	ids := make([]string, 0, len(s.coders))
	for i := range s.coders {
		ids = append(ids, s.coders[i].ID())
	}
	return ids
}

func (s *Server) coderByID(id string) *coder.Manager {
	for i := range s.coders {
		if s.coders[i].ID() == id {
			return s.coders[i]
		}
	}
	return nil
}

// SetUnusableCoders takes why installed coders are not served, by id.
func (s *Server) SetUnusableCoders(reasons map[string]string) { s.unusable = reasons }

func (s *Server) coderRename(id string) string {
	co := s.coderByID(id)
	if co == nil {
		return ""
	}
	return coder.RenameMode(co.Coder())
}

// coderFromRequest picks the coder addressed by the request's "coder" form or
// query value, see unnamedCoder for a request that names none.
func (s *Server) coderFromRequest(c *gin.Context) (*coder.Manager, error) {
	raw := c.PostForm("coder")
	if raw == "" {
		raw = c.Query("coder")
	}
	if raw == "" {
		return s.unnamedCoder(c), nil
	}
	if co := s.coderByID(raw); co != nil {
		return co, nil
	}
	if reason := s.unusable[raw]; reason != "" {
		return nil, errors.New(reason)
	}
	return nil, errors.New(`Unknown coder "` + raw + `".`)
}

// unnamedCoder is the coder of a request that names none: the one the calling
// assistant or global trigger runs on, else the first active one.
func (s *Server) unnamedCoder(c *gin.Context) *coder.Manager {
	if caller, err := s.actingCaller(c); err == nil {
		id, _ := s.assistants.Events().CallerPick(caller)
		if co := s.coderByID(id); co != nil {
			return co
		}
	}
	return s.coders[0]
}

// coderBase returns the canonical URL prefix of a coder's scoped pages. They
// are settings of one coder, so they live under the settings.
func (s *Server) coderBase(co *coder.Manager) string {
	return "/settings/coders/" + co.ID()
}

// settingsNav builds the settings sidebar for a page that is not coder
// scoped. The coder entries then lead to the instructions and none is marked.
func (s *Server) settingsNav(active string) render.SettingsNav {
	return s.coderSettingsNav(active, nil, "")
}

// coderSettingsNav builds the settings sidebar for a coder page: the page's
// own coder is marked, and every coder entry keeps the section, so switching
// the coder stays on instructions, agents, skills or models.
func (s *Server) coderSettingsNav(active string, co *coder.Manager, section string) render.SettingsNav {
	nav := render.SettingsNav{
		Active:  active,
		Section: section,
		Reviews: s.backups.PendingReviewCount(),
		Ollama:  ollama.Available(),
	}
	if co != nil {
		nav.Selected = co.ID()
		nav.StatusLine = coderHasStatusLine(co)
	}
	target := section
	if target == "" {
		target = "instructions"
	}
	for i := range s.coders {
		// A section only one coder has cannot be kept when the coder changes,
		// so such a row leads to the instructions instead of a page that coder
		// does not have.
		row := target
		if row == statusLineSection && !coderHasStatusLine(s.coders[i]) {
			row = "instructions"
		}
		nav.Coders = append(nav.Coders, render.SettingsCoder{
			ID:  s.coders[i].ID(),
			URL: s.coderBase(s.coders[i]) + "/" + row,
		})
	}
	return nav
}

// coderTitle prefixes a section title with the coder label when several
// coders are active, matching the page header.
func (s *Server) coderTitle(co *coder.Manager, section string) string {
	if !s.multiCoder() {
		return section
	}
	return render.CoderLabel(co.ID()) + " " + section
}

// redirectMovedCoderPath forwards a coder page URL from before the pages moved
// under the settings (/coders/<coder>/...) to its canonical path, keeping the
// rest of the path and the query. 308 keeps method and body, so a form of a
// page loaded before the move still saves.
// TODO(v2.0.0): drop together with the pre-settings routes.
func (s *Server) redirectMovedCoderPath(co *coder.Manager) gin.HandlerFunc {
	old := "/coders/" + co.ID()
	return func(c *gin.Context) {
		target := s.coderBase(co) + strings.TrimPrefix(c.Request.URL.Path, old)
		if q := c.Request.URL.RawQuery; q != "" {
			target += "?" + q
		}
		c.Redirect(http.StatusPermanentRedirect, target)
	}
}

// redirectLegacyCoderPath forwards a pre-canonical coder page URL (top-level
// /instructions, /agents, /skills, coder picked via query or form field) to
// the coder's base plus the same path. 308 keeps method and body, so stale
// forms and bookmarks replay against the canonical route.
// TODO(v2.0.0): drop together with the legacy routes.
func (s *Server) redirectLegacyCoderPath(c *gin.Context) {
	co, err := s.coderFromRequest(c)
	if err != nil {
		section := strings.SplitN(strings.TrimPrefix(c.Request.URL.Path, "/"), "/", 2)[0]
		s.redirectWithFlash(c, s.coderBase(s.coders[0])+"/"+section, "", err.Error())
		return
	}
	c.Redirect(http.StatusPermanentRedirect, s.coderBase(co)+c.Request.URL.Path)
}

// resolveRunning finds the coder owning the live session with the given
// identifier, also under an address it had before (coder.Manager.Addressed).
// On a miss it keeps the most specific error: any validation or refusal error
// wins over plain "no active session".
func (s *Server) resolveRunning(rawID string) (*coder.Manager, coder.Running, error) {
	return s.resolveIn(rawID, (*coder.Manager).ResolveRunning)
}

// resolveRunningSession is resolveRunning for an action on a session: an
// address that names a stored session of its own is that session, never the
// coder that carried it before (coder.Manager.ResolveRunningSession).
func (s *Server) resolveRunningSession(rawID string) (*coder.Manager, coder.Running, error) {
	return s.resolveIn(rawID, (*coder.Manager).ResolveRunningSession)
}

func (s *Server) resolveIn(rawID string, resolve func(*coder.Manager, string) (coder.Running, error)) (*coder.Manager, coder.Running, error) {
	var firstErr error
	for i := range s.coders {
		r, err := resolve(s.coders[i], rawID)
		if err == nil {
			return s.coders[i], r, nil
		}
		if firstErr == nil || (errors.Is(firstErr, coder.ErrNotRunning) && !errors.Is(err, coder.ErrNotRunning)) {
			firstErr = err
		}
	}
	return nil, coder.Running{}, firstErr
}

// addressed answers the id of the running coder key was an address of
// (coder.Manager.Addressed). A page opened before holds that address, so the
// coder's terminal answers to it.
func (s *Server) addressed(key string) (string, bool) {
	return s.addressedBy(key, (*coder.Manager).Addressed)
}

func (s *Server) addressedBy(key string, address func(*coder.Manager, string) (coder.Running, bool)) (string, bool) {
	for i := range s.coders {
		if r, ok := address(s.coders[i], key); ok {
			return r.Identifier, true
		}
	}
	return "", false
}

// coderID is the id a request names a coder by, the one it runs now when the
// request holds an address it had before, see addressed. A job or a trigger
// keeps the id the coder's signals carry.
func (s *Server) coderID(raw string) string {
	id := strings.TrimSpace(raw)
	if moved, ok := s.addressed(id); ok {
		return moved
	}
	return id
}

// coderAddress serves the routes of a coder's terminal under the id it runs
// now when the request names an address it had before, see addressed.
func (s *Server) coderAddress(c *gin.Context) {
	s.readdress(c, (*coder.Manager).Addressed)
}

// coderSessionAddress serves the routes that act on a session under the id
// its coder runs now only for the key it was started under, which names no
// session (coder.Manager.KeyedAs). Any other address is a session of its own
// and stays one, so deleting a session a coder left never reaches the coder.
func (s *Server) coderSessionAddress(c *gin.Context) {
	s.readdress(c, (*coder.Manager).KeyedAs)
}

func (s *Server) readdress(c *gin.Context, address func(*coder.Manager, string) (coder.Running, bool)) {
	if id, ok := s.addressedBy(c.Param("id"), address); ok {
		for i := range c.Params {
			if c.Params[i].Key == "id" {
				c.Params[i].Value = id
			}
		}
	}
	c.Next()
}

// coderPageAddress moves a coder's page from an address it had before to the
// id it runs now, see addressed, so a reload stands at the address the coder
// keeps once it stops.
func (s *Server) coderPageAddress(c *gin.Context) {
	id, ok := s.addressed(c.Param("id"))
	if !ok {
		c.Next()
		return
	}
	target := accessOf(c).Base + "/coders/" + id
	if q := c.Request.URL.RawQuery; q != "" {
		target += "?" + q
	}
	c.Header("Cache-Control", "no-store")
	c.Redirect(http.StatusSeeOther, target)
	c.Abort()
}

// resolveResumable finds the coder owning the stored session with the given id.
func (s *Server) resolveResumable(rawID string) (*coder.Manager, coder.Session, error) {
	var firstErr error
	for i := range s.coders {
		stored, err := s.coders[i].ResolveResumable(rawID)
		if err == nil {
			return s.coders[i], stored, nil
		}
		if firstErr == nil {
			firstErr = err
		}
	}
	return nil, coder.Session{}, firstErr
}

// coderForSession locates the coder responsible for a session id, live or
// stored, for the session file endpoints.
func (s *Server) coderForSession(rawID string) (*coder.Manager, error) {
	co, _, errRun := s.resolveRunningSession(rawID)
	if errRun == nil {
		return co, nil
	}
	if stored, _, err := s.resolveResumable(rawID); err == nil {
		return stored, nil
	}
	return nil, errRun
}

// coderForInput routes input and resize to the owning coder. While a browser
// stream is attached the owner is found without touching the process table,
// keeping the per-keystroke path fork-free.
func (s *Server) coderForInput(rawID string) (*coder.Manager, error) {
	for i := range s.coders {
		if s.coders[i].OwnsStream(rawID) {
			return s.coders[i], nil
		}
	}
	co, _, err := s.resolveRunning(rawID)
	return co, err
}
