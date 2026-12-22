package opencode

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"sync"
	"testing"
	"time"

	"github.com/marein/dev-cockpit/internal/coder"
)

// modelAnswer is `GET /api/model` of 2.6.4, cut to what is read plus what
// tests the seams: variants that are no level, a model that names no bound,
// a zero input and a name no turn could carry.
const modelAnswer = `{"location":{"directory":"/work"},"data":[
 {"id":"mimo-v2.6-flash-free","providerID":"opencode","variants":[],"limit":{"context":200000,"output":32000}},
 {"id":"big-pickle","providerID":"opencode","name":"Big Pickle","variants":[],"limit":{"context":200000,"input":160000,"output":32000}},
 {"id":"no-bound","providerID":"opencode","variants":[],"limit":{"context":0,"output":32768}},
 {"id":"zero-input","providerID":"opencode","variants":[],"limit":{"context":200000,"input":0,"output":32768}},
 {"id":"anthropic/claude-haiku-4.5","providerID":"openrouter","limit":{"context":144000,"input":128000,"output":32000},
  "variants":[{"id":"max","settings":{}},{"id":"default"},{"id":"high"},{"id":"Not A Level"}]},
 {"id":"two words","providerID":"opencode","variants":[],"limit":{"context":1,"output":1}},
 {"id":"","providerID":"opencode","variants":[],"limit":{"context":1,"output":1}}
]}`

// apiServer is a server of the API behind its password, which answers no
// plugin on the first question, like one that just booted.
func apiServer(t *testing.T, handle http.HandlerFunc) *throwawayServe {
	t.Helper()
	asked := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if user, password, _ := r.BasicAuth(); user != "opencode" || password != "pw" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if r.URL.Path == "/api/plugin" {
			if asked++; asked == 1 {
				_, _ = io.WriteString(w, `{"data":[]}`)
				return
			}
			_, _ = io.WriteString(w, `{"data":[{"id":"models"}]}`)
			return
		}
		if r.URL.Path == "/api/model" && asked < 2 {
			_, _ = io.WriteString(w, `{"data":[]}`)
			return
		}
		handle(w, r)
	}))
	t.Cleanup(srv.Close)
	return &throwawayServe{base: srv.URL, password: "pw", client: srv.Client()}
}

func TestTheModelListReadsTheNamesTheirWindowsAndTheirLevels(t *testing.T) {
	s := apiServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/api/model" {
			t.Errorf("asked %s %s", r.Method, r.URL.Path)
		}
		_, _ = io.WriteString(w, modelAnswer)
	})
	entries, err := readModels(context.Background(), s)
	if err != nil {
		t.Fatal(err)
	}
	want := []modelEntry{
		{Name: "opencode/big-pickle", Window: 160_000},
		{Name: "opencode/mimo-v2.6-flash-free", Window: 200_000},
		{Name: "opencode/no-bound"},
		{Name: "opencode/zero-input", Window: 200_000},
		{Name: "openrouter/anthropic/claude-haiku-4.5", Window: 128_000, Variants: []string{"high", "max"}},
	}
	if !reflect.DeepEqual(entries, want) {
		t.Fatalf("want %+v, got %+v", want, entries)
	}
}

// A refused list is an error, so the cache keeps what stood.
func TestARefusedModelListIsAnError(t *testing.T) {
	s := apiServer(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = io.WriteString(w, `{"_tag":"ServiceUnavailableError","message":"starting"}`)
	})
	if _, err := readModels(context.Background(), s); err == nil || err.Error() != "starting" {
		t.Fatalf("want opencode's words, got %v", err)
	}
}

// The window is read off the same cache the names come from: nothing before
// the first fetch came back, which also starts it, then the bound the
// model named, zero for a name the list does not hold and for a model that
// named none.
func TestTheWindowIsReadOffTheSameList(t *testing.T) {
	c := &Coder{modelCache: coder.NewModelList(modelListTTL, func(context.Context) ([]modelEntry, error) {
		return []modelEntry{{Name: "opencode/big-pickle", Window: 160_000}, {Name: "opencode/no-bound"}}, nil
	})}
	if got := c.modelWindow("opencode/big-pickle"); got != 0 {
		t.Fatalf("want nothing while the first fetch runs, got %d", got)
	}
	waitFetched(t, c)
	if got := c.modelWindow("opencode/big-pickle"); got != 160_000 {
		t.Fatalf("want the bound the model named, got %d", got)
	}
	for _, name := range []string{"opencode/no-bound", "opencode/no-such", "big-pickle", ""} {
		if got := c.modelWindow(name); got != 0 {
			t.Fatalf("want no window for %q, got %d", name, got)
		}
	}
	if got := (&Coder{}).modelWindow("opencode/big-pickle"); got != 0 {
		t.Fatalf("want nothing from a coder without a cache, got %d", got)
	}
}

// waitFetched waits until the coder's list holds what its first fetch
// brought. A read inside the TTL starts no second fetch.
func waitFetched(t *testing.T, c *Coder) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if len(c.modelCache.Entries(time.Now())) > 0 {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("the first fetch never came back")
}

// The warm up at the serve start is the coder's list capability alone: a coder
// with no conversation probe at all starts its first fetch when asked, so the
// New coder dialog of a host whose opencode cannot hold a conversation opens
// filled the same way.
func TestWarmingTheModelsHangsOnNoOtherCapability(t *testing.T) {
	var mu sync.Mutex
	runs := 0
	c := &Coder{modelCache: coder.NewModelList(modelListTTL, func(context.Context) ([]modelEntry, error) {
		mu.Lock()
		defer mu.Unlock()
		runs++
		return []modelEntry{{Name: "opencode/big-pickle"}}, nil
	})}
	c.models = coder.NewModelRepository(nil, "opencode", opencodeModelsNote, c.cliModels)
	coder.WarmModels(c)
	waitFetched(t, c)
	mu.Lock()
	defer mu.Unlock()
	if runs != 1 {
		t.Fatalf("want the warm up to start the first fetch, got %d runs", runs)
	}
}
