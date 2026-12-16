package web

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"

	ginsessions "github.com/gin-contrib/sessions"
	"github.com/gin-contrib/sessions/cookie"
	"github.com/gin-gonic/gin"
	"github.com/marein/dev-cockpit/internal/eventbus"
	"github.com/marein/dev-cockpit/internal/settings"
)

// Auto submit is on where nothing was ever chosen, so an install from before
// the switch keeps sending its recordings; only an explicit off holds them.
func TestVoiceAutoSubmitDefault(t *testing.T) {
	cases := []struct {
		stored string
		want   bool
	}{
		{"", true},
		{"on", true},
		{"off", false},
	}
	for _, tc := range cases {
		s := &Server{settings: settings.New(filepath.Join(t.TempDir(), "settings.json"))}
		if tc.stored != "" {
			s.settings.Set(voiceAutoSubmitKey, tc.stored)
		}
		if got := s.voiceAutoSubmit(); got != tc.want {
			t.Errorf("stored %q: voiceAutoSubmit() = %v, want %v", tc.stored, got, tc.want)
		}
	}
	if !(&Server{}).voiceAutoSubmit() {
		t.Error("a server without a settings store does not submit")
	}
}

// The switch is a checkbox: a post without it means off, and every save
// writes the choice and tells open conversations to pull it again.
func TestVoiceAutoSubmitSave(t *testing.T) {
	gin.SetMode(gin.TestMode)
	s := &Server{settings: settings.New(filepath.Join(t.TempDir(), "settings.json")), bus: eventbus.New()}
	r := gin.New()
	r.Use(ginsessions.Sessions("session", cookie.NewStore([]byte("test-key"))))
	r.POST(voiceSettingsPath, s.handleSettingsVoiceSave)
	events, cancel := s.bus.Subscribe()
	defer cancel()
	for _, tc := range []struct {
		form url.Values
		want string
	}{
		{url.Values{"stt": {"auto"}}, "off"},
		{url.Values{"stt": {"auto"}, "auto-submit": {"on"}}, "on"},
		{url.Values{"auto-submit": {"yes"}}, "off"},
	} {
		req := httptest.NewRequest(http.MethodPost, voiceSettingsPath, strings.NewReader(tc.form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != http.StatusSeeOther {
			t.Fatalf("%v: status %d, want 303", tc.form, w.Code)
		}
		if got := s.settings.Get(voiceAutoSubmitKey); got != tc.want {
			t.Errorf("%v: stored %q, want %q", tc.form, got, tc.want)
		}
		select {
		case ev := <-events:
			if ev.Type != "assistant" {
				t.Errorf("%v: published %q, want assistant", tc.form, ev.Type)
			}
		default:
			t.Errorf("%v: no assistant signal was published", tc.form)
		}
	}
}
