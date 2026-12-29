package web

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	ginsessions "github.com/gin-contrib/sessions"
	"github.com/gin-gonic/gin"
	"github.com/marein/dev-cockpit/internal/localapi"
	"github.com/marein/dev-cockpit/internal/web/render"
	"golang.org/x/crypto/bcrypt"
)

const (
	sessionUserKey  = "user"
	flashMessageKey = "flash_message"
	flashLevelKey   = "flash_level"
	flashProjectKey = "flash_project"
	csrfTokenKey    = "csrf_token"
	csrfFieldName   = "csrf_token"

	saveSessionErrorMessage = "We couldn't save your session. Please try again."
	sessionExpiredMessage   = "Your session has expired. Reload the page to sign in again."
)

type loginForm struct {
	Username string `form:"username" binding:"required"`
	Password string `form:"password" binding:"required"`
	Next     string `form:"next"`
}

func (s *Server) handleLoginGet(c *gin.Context) {
	if s.authenticated(c) {
		c.Redirect(http.StatusSeeOther, "/")
		return
	}
	c.HTML(http.StatusOK, "login.gohtml", render.LoginData{
		Page: s.page(c, "Login", ""),
		Next: safeRedirectPath(c.Query("next")),
	})
}

func (s *Server) handleLoginPost(c *gin.Context) {
	ip := c.ClientIP()
	// Preserve the post-login destination across failed attempts.
	next := safeRedirectPath(c.PostForm("next"))
	loginPath := "/login"
	if next != "/" {
		loginPath = "/login?next=" + url.QueryEscape(next)
	}
	if ok, retry := s.loginLimiter.allow(ip); !ok {
		s.respondBlocked(c, loginPath, retry)
		return
	}

	var form loginForm
	if !s.decodeForm(c, &form, loginPath) {
		return
	}
	form.Username = strings.TrimSpace(form.Username)
	if form.Username != s.cfg.AuthUsername || bcrypt.CompareHashAndPassword([]byte(s.cfg.AuthPasswordHash), []byte(form.Password)) != nil {
		if justBlocked := s.loginLimiter.fail(ip); justBlocked {
			s.respondBlocked(c, loginPath, s.cfg.LoginRateBlock)
			return
		}
		s.redirectWithFlash(c, loginPath, "", "Invalid username or password.")
		return
	}
	s.loginLimiter.reset(ip)
	sess := ginsessions.Default(c)
	sess.Clear()
	sess.Set(sessionUserKey, form.Username)
	if err := sess.Save(); err != nil {
		s.renderError(c, http.StatusInternalServerError, "Something went wrong", saveSessionErrorMessage)
		return
	}
	c.Redirect(http.StatusSeeOther, next)
}

// respondBlocked sends the rate-limit flash and a Retry-After header.
func (s *Server) respondBlocked(c *gin.Context, loginPath string, retry time.Duration) {
	secs := int((retry + time.Second - 1) / time.Second)
	c.Header("Retry-After", strconv.Itoa(secs))
	s.redirectWithFlash(c, loginPath, "", fmt.Sprintf("Too many failed attempts. Try again in %d seconds.", secs))
}

func (s *Server) handleLogout(c *gin.Context) {
	sess := ginsessions.Default(c)
	sess.Clear()
	if err := sess.Save(); err != nil {
		s.renderError(c, http.StatusInternalServerError, "Something went wrong", saveSessionErrorMessage)
		return
	}
	c.Redirect(http.StatusSeeOther, "/login")
}

func (s *Server) requireAuth(c *gin.Context) {
	if s.authenticated(c) {
		c.Next()
		return
	}
	if c.Request.Method == http.MethodGet && !wantsJSON(c.Request) {
		c.Redirect(http.StatusSeeOther, "/login?next="+c.Request.URL.EscapedPath())
		c.Abort()
		return
	}
	// Programmatic callers (the editor's fetches, the upload XHR) get the same
	// JSON {error} contract as every other error — keyed off the same wantsJSON
	// predicate — so they can show a clean toast instead of choking on an HTML
	// login page or a plain-text "Unauthorized" body.
	s.renderError(c, http.StatusUnauthorized, "Session expired", sessionExpiredMessage)
}

func (s *Server) authenticated(c *gin.Context) bool {
	if s.localCall(c) {
		return true
	}
	user, _ := ginsessions.Default(c).Get(sessionUserKey).(string)
	return user == s.cfg.AuthUsername
}

// localCall reports whether the request arrived on the local socket. That is
// how an assistant acts on the cockpit: through the same handlers a browser
// uses, so the serve process stays the only writer of its state. Reaching the
// socket is the whole credential, see LocalHandler.
//
// It answers whether the caller may act, and nothing else. Who is acting is a
// different question with a different answer, see callingAssistant: several
// assistants share this socket, and so does a person at a shell.
func (s *Server) localCall(c *gin.Context) bool {
	local, _ := c.Request.Context().Value(localCallKey).(bool)
	return local
}

// callingAssistant is which assistant sent this request, empty when none did.
// Every command an assistant runs carries its id on the group's --as flag, the
// way its instructions spell every call, and the local API client puts it on
// the wire, so a command run by a turn says who it is and a command typed by a
// person says nothing.
//
// The id is checked against the assistants that exist, so a stale id from a
// deleted assistant does not act as one, and an invented value reaches
// nothing. Everything that has to be charged to somebody refuses on an empty
// answer rather than picking one: with several assistants, guessing means
// steering a coder in somebody else's name.
func (s *Server) callingAssistant(c *gin.Context) string {
	if !s.localCall(c) {
		return ""
	}
	id := strings.TrimSpace(c.GetHeader(localapi.AssistantHeader))
	if id == "" {
		return ""
	}
	if _, err := s.assistants.Get(id); err != nil {
		return ""
	}
	return id
}

// callingTrigger is which global trigger sent this request, its reaction being
// the caller, empty when none did. It is an identity of its own beside
// callingAssistant: the id is checked against the global triggers that exist,
// and what a trigger may not do is refused in front of the handlers, see
// refuseTrigger.
func (s *Server) callingTrigger(c *gin.Context) string {
	if !s.localCall(c) || s.assistants == nil {
		return ""
	}
	id := strings.TrimSpace(c.GetHeader(localapi.AssistantHeader))
	if _, ok := s.assistants.Events().Global(id); !ok {
		return ""
	}
	return id
}

// actingCaller is the assistant or the global trigger that sent this request,
// for every action both take: it owns what comes of it, an approval, a compose
// run, a tab.
func (s *Server) actingCaller(c *gin.Context) (string, error) {
	if id := s.callingTrigger(c); id != "" {
		return id, nil
	}
	return s.assistantCaller(c)
}

// assistantCaller is callingAssistant with the sentence a refusal carries. The
// sentence names the flag, because the one caller that can hit this and do
// something about it is a turn that dropped it from the command its
// instructions spell out.
func (s *Server) assistantCaller(c *gin.Context) (string, error) {
	if id := s.callingAssistant(c); id != "" {
		return id, nil
	}
	return "", errors.New(assistantCallerRefusal)
}

// assistantCallerRefusal is what a call that needs an owner reads when none
// was named or the one named does not exist.
const assistantCallerRefusal = "This needs to come from an assistant. Run it with --as <your id>, the way your instructions spell every command, and check that the id is a live assistant."

// assistantName is what one assistant is called, for a sentence or a row that
// names it. An id that resolves to nothing still needs a word.
func (s *Server) assistantName(id string) string {
	if id == "" {
		return ""
	}
	if instance, err := s.assistants.Get(id); err == nil && strings.TrimSpace(instance.Title) != "" {
		return instance.Title
	}
	return "Another assistant"
}

func (s *Server) page(c *gin.Context, title, activeTab string) render.Page {
	if g, ok := guestOf(c); ok {
		return s.guestPage(c, g, title, activeTab)
	}
	sess := ginsessions.Default(c)
	var message, level, flashProject string
	// A page's own pull on an action's event can come before the page that
	// action redirects to, which is where its flash belongs.
	if c.GetHeader(pullHeader) == "" {
		message, _ = sess.Get(flashMessageKey).(string)
		level, _ = sess.Get(flashLevelKey).(string)
		flashProject, _ = sess.Get(flashProjectKey).(string)
	}
	if message != "" || level != "" || flashProject != "" {
		sess.Delete(flashMessageKey)
		sess.Delete(flashLevelKey)
		sess.Delete(flashProjectKey)
		_ = sess.Save()
	}
	user, _ := sess.Get(sessionUserKey).(string)
	token := s.csrfToken(c)
	qn := s.quicknav(c)
	steered, prefill, steerers := s.steerMarks()
	return render.Page{
		Title:             title,
		ActiveTab:         activeTab,
		Flash:             render.Flash{Message: message, Level: level},
		FlashProject:      flashProject,
		CSRFToken:         token,
		User:              user,
		MultiCoder:        s.multiCoder(),
		QuickNav:          qn,
		Jingle:            s.selectedJingle(),
		AssistantNews:     qn.AssistantNews(),
		TriggerNews:       s.anyTriggerNews(),
		BackupReviewCount: s.backups.PendingReviewCount(),
		Setup:             s.setupStatus(c),
		SetupWay:          s.setupWay(c),
		UnreadNews:        s.notifier.UnreadCount(),
		Steered:           steered,
		SteerPrefill:      prefill,
		Steerers:          steerers,
		Working:           s.activity.Working(),
		Host:              s.host.Stats(),
		Links:             render.NewStatusLinks(qn.AllProjects, qn.CurrentProject),
		Cost:              s.costStatus(),
	}
}

// maxFlashBytes bounds a flash. It rides the session cookie, which takes
// 4096 bytes once its values are encoded, signed and encoded again, next to
// the user, the CSRF token and the name of the row the flash belongs to.
const maxFlashBytes = 1024

func setFlash(sess ginsessions.Session, message, errMsg string) {
	switch {
	case message != "":
		putFlash(sess, message, "success")
	case errMsg != "":
		putFlash(sess, errMsg, "error")
	}
}

// putFlash is where every flash enters the session, cut to maxFlashBytes so
// no message overflows the cookie.
func putFlash(sess ginsessions.Session, message, level string) {
	if len(message) > maxFlashBytes {
		end := maxFlashBytes - len("…")
		for end > 0 && !utf8.RuneStart(message[end]) {
			end--
		}
		message = message[:end] + "…"
	}
	sess.Set(flashMessageKey, message)
	sess.Set(flashLevelKey, level)
}

func (s *Server) finishRedirect(c *gin.Context, sess ginsessions.Session, location string) {
	if err := sess.Save(); err != nil {
		s.renderError(c, http.StatusInternalServerError, "Something went wrong", saveSessionErrorMessage)
		return
	}
	if strings.Contains(location, "#") && c.GetHeader("Pe-Request") == "1" {
		c.Header("Pe-Location", location)
		c.Status(http.StatusOK)
		return
	}
	c.Redirect(http.StatusSeeOther, location)
}

// redirectWithInfo carries a notice that is not an outcome: the area entries
// send one when there is nothing to open yet. It renders as the info notice,
// so a cockpit that is merely still empty does not read like a failure.
func (s *Server) redirectWithInfo(c *gin.Context, location, message string) {
	sess := ginsessions.Default(c)
	if message != "" {
		putFlash(sess, message, "info")
	}
	s.finishRedirect(c, sess, location)
}

func (s *Server) redirectWithFlash(c *gin.Context, location, message, errMsg string) {
	sess := ginsessions.Default(c)
	setFlash(sess, message, errMsg)
	s.finishRedirect(c, sess, location)
}

// redirectWithAnchoredFlash carries the flash to the page section identified
// by anchor: the redirect jumps there and the section renders the flash next
// to the action; the layout suppresses the global alert whenever the anchor
// marker is set. Same pattern as the per-project flash on the projects page.
func (s *Server) redirectWithAnchoredFlash(c *gin.Context, path, anchor, message, errMsg string) {
	ginsessions.Default(c).Set(flashProjectKey, anchor)
	s.redirectWithFlash(c, path+"#"+anchor, message, errMsg)
}

// anchoredFlashResponse sets the anchored flash and either redirects (a
// normal form post) or, for an XHR caller or the create dialog, returns the
// target as JSON so the caller can navigate itself. The flash sits in the
// session either way, so the following GET renders it once.
func (s *Server) anchoredFlashResponse(c *gin.Context, path, anchor, message, errMsg string) {
	if !wantsJSON(c.Request) && !inFormModal(c) {
		s.redirectWithAnchoredFlash(c, path, anchor, message, errMsg)
		return
	}
	sess := ginsessions.Default(c)
	sess.Set(flashProjectKey, anchor)
	setFlash(sess, message, errMsg)
	if err := sess.Save(); err != nil {
		s.renderError(c, http.StatusInternalServerError, "Something went wrong", saveSessionErrorMessage)
		return
	}
	c.JSON(http.StatusOK, gin.H{"location": path + "#" + anchor})
}

func (s *Server) redirectWithProjectFlash(c *gin.Context, project, message, errMsg string) {
	if project == "" {
		s.redirectWithFlash(c, "/projects", message, errMsg)
		return
	}
	ginsessions.Default(c).Set(flashProjectKey, project)
	s.redirectWithFlash(c, "/projects#project-"+project, message, errMsg)
}

func safeRedirectPath(path string) string {
	if path == "" || path[0] != '/' {
		return "/"
	}
	// Browsers normalise backslashes to forward slashes and strip tab/CR/LF for
	// http(s) URLs, so /\host and /<tab>/host resolve off-site even though they
	// are not //host. Go's url parser disagrees, so reject these byte sequences
	// outright rather than relying on net/url to flag them.
	for i := 0; i < len(path); i++ {
		switch path[i] {
		case '\\', '\t', '\n', '\r':
			return "/"
		}
	}
	if strings.HasPrefix(path, "//") {
		return "/"
	}
	return path
}

// formReturn resolves a safe in-app URL to return to from a create form's
// Cancel, taken from the ?return query and defaulting to the projects page.
func (s *Server) formReturn(c *gin.Context) string {
	if r := safeRedirectPath(strings.TrimSpace(c.Query("return"))); r != "/" {
		return r
	}
	return "/projects"
}

func (s *Server) csrfMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		// A local caller has no session and no form, its token is the whole
		// credential, so the cross site protection has nothing to protect here.
		if s.localCall(c) {
			c.Next()
			return
		}
		token := s.csrfToken(c)
		if isUnsafeMethod(c.Request.Method) {
			got := c.GetHeader("X-CSRF-Token")
			if got == "" {
				got = c.PostForm(csrfFieldName)
			}
			if got == "" || subtle.ConstantTimeCompare([]byte(got), []byte(token)) != 1 {
				s.renderError(c, http.StatusForbidden, "Forbidden",
					"Your session expired or the form is no longer valid. Reload the page and try again.")
				return
			}
		}
		c.Next()
	}
}

func (s *Server) csrfToken(c *gin.Context) string {
	return s.sessionValue(c, csrfTokenKey)
}

// sessionValue reads a per session random value, making it on first use.
// Nothing an in-flight action depends on may live here: the store is the
// cookie, a value minted by one request only reaches the browser with that
// request's response, and two concurrent requests that both find the key
// missing mint two different values. The CSRF token is safe because a page
// render mints it long before any form posts it back; the askpass bridge
// was not, which is why its questions are addressed by project now and not
// by a session value.
func (s *Server) sessionValue(c *gin.Context, key string) string {
	sess := ginsessions.Default(c)
	if value, _ := sess.Get(key).(string); value != "" {
		return value
	}
	value := randomURLToken()
	sess.Set(key, value)
	_ = sess.Save()
	return value
}

func isUnsafeMethod(method string) bool {
	switch method {
	case http.MethodGet, http.MethodHead, http.MethodOptions, http.MethodTrace:
		return false
	default:
		return true
	}
}

func randomURLToken() string {
	var raw [32]byte
	if _, err := rand.Read(raw[:]); err != nil {
		panic("generate random token: " + err.Error())
	}
	return base64.RawURLEncoding.EncodeToString(raw[:])
}
