package web

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/marein/dev-cockpit/internal/config"
	"github.com/marein/dev-cockpit/internal/terminal"
	"github.com/marein/dev-cockpit/internal/tmux"
)

// askedStream is a terminal that notes the size a browser attaches with, and
// whose browser leaves once it read the first frame.
type askedStream struct {
	asked []string
	end   context.CancelFunc
}

func (a *askedStream) Resolve(string) error { return nil }

func (a *askedStream) AttachStream(_, cols, rows string) (terminal.Attachment, error) {
	a.asked = append(a.asked, cols+"x"+rows)
	return terminal.Attachment{Session: "s", Cols: 120, Rows: 40}, nil
}

func (a *askedStream) DetachStream(string) {}

func (a *askedStream) RefreshStream(string, int64) (terminal.Attachment, bool) {
	return terminal.Attachment{}, false
}

func (a *askedStream) StreamDelta(string, int64) ([]byte, int64, bool) { return nil, 0, false }

func (a *askedStream) StreamUpdated(string) (<-chan struct{}, bool) {
	return make(chan struct{}), true
}

func (a *askedStream) StreamModes(string) (tmux.PaneModes, bool) { return tmux.PaneModes{}, false }

func (a *askedStream) StreamExited(string) bool {
	a.end()
	return false
}

func (a *askedStream) Resnapshot(string) (terminal.Attachment, bool) {
	return terminal.Attachment{}, false
}

// A browser that comes back sends the id of the last event on its own, but
// only where the stream gave one.
func TestATerminalStreamAttachesWithoutTheOldSizeWhenItsBrowserComesBack(t *testing.T) {
	gin.SetMode(gin.TestMode)
	src := &askedStream{}
	s := &Server{cfg: config.Config{StreamHeartbeatInterval: time.Second}}
	r := gin.New()
	r.GET("/stream", func(c *gin.Context) { s.streamTerminal(c, src, "t") })
	open := func(last string) string {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		src.end = cancel
		req := httptest.NewRequest(http.MethodGet, "/stream?cols=120&rows=23", nil).WithContext(ctx)
		if last != "" {
			req.Header.Set("Last-Event-ID", last)
		}
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		return rec.Body.String()
	}
	last := ""
	for _, line := range strings.Split(open(""), "\n") {
		if id, ok := strings.CutPrefix(line, "id: "); ok {
			last = id
		}
	}
	if last == "" {
		t.Fatal("the stream names no event, so a browser that comes back cannot say so")
	}
	open(last)
	if got := strings.Join(src.asked, " "); got != "120x23 x" {
		t.Fatalf("attached with %q", got)
	}
}
