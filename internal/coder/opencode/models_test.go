package opencode

import (
	"context"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/marein/dev-cockpit/internal/coder"
)

// verboseModelList is `opencode models --verbose` as 1.18.32 prints it, the
// first block whole and the rest cut to the fields the parser reads plus
// what tests the seams: a model with an input bound below its context, one
// with a context alone, one whose limit names neither, a name without a
// block, a block under a line that is no name, and a block that is no JSON.
const verboseModelList = `opencode/big-pickle
{
  "id": "big-pickle",
  "providerID": "opencode",
  "name": "Big Pickle",
  "family": "big-pickle",
  "api": {
    "id": "big-pickle",
    "url": "https://opencode.ai/zen/v1",
    "npm": "@ai-sdk/openai-compatible"
  },
  "status": "active",
  "headers": {},
  "options": {},
  "cost": {
    "input": 0,
    "output": 0,
    "cache": {
      "read": 0,
      "write": 0
    }
  },
  "limit": {
    "context": 200000,
    "input": 160000,
    "output": 32000
  },
  "capabilities": {
    "temperature": true,
    "reasoning": true,
    "toolcall": true,
    "interleaved": {
      "field": "reasoning_content"
    }
  },
  "release_date": "2025-10-17",
  "variants": {}
}
github-copilot/claude-haiku-4.5
{
  "id": "claude-haiku-4.5",
  "providerID": "github-copilot",
  "limit": {
    "context": 144000,
    "input": 128000,
    "output": 32000
  },
  "variants": {
    "max": {
      "thinking": {
        "budgetTokens": 31999
      }
    },
    "high": {},
    "Not A Level": {}
  }
}
opencode/mimo-v2.6-flash-free
{
  "id": "mimo-v2.6-flash-free",
  "providerID": "opencode",
  "limit": {
    "context": 200000,
    "output": 32000
  }
}
opencode/no-bound
{
  "id": "no-bound",
  "providerID": "opencode",
  "limit": {
    "output": 32768
  }
}
opencode/no-block
WARN some warning text
{
  "id": "orphan",
  "providerID": "opencode",
  "limit": {
    "context": 999999
  }
}
  github-copilot/gpt-5.4-mini  
{
  "id": "gpt-5.4-mini",
  not json at all
}
not a model at all
`

func TestTheModelListReadsTheNamesTheirWindowsAndTheirVariants(t *testing.T) {
	entries := parseModelList(verboseModelList)
	want := []modelEntry{
		{Name: "opencode/big-pickle", Window: 160_000},
		{Name: "github-copilot/claude-haiku-4.5", Window: 128_000, Variants: []string{"high", "max"}},
		{Name: "opencode/mimo-v2.6-flash-free", Window: 200_000},
		{Name: "opencode/no-bound"},
		{Name: "opencode/no-block"},
		{Name: "github-copilot/gpt-5.4-mini"},
	}
	if len(entries) != len(want) {
		t.Fatalf("want %d models, got %v", len(want), entries)
	}
	for i := range want {
		if !reflect.DeepEqual(entries[i], want[i]) {
			t.Fatalf("entry %d: want %+v, got %+v", i, want[i], entries[i])
		}
	}
	if parseModelList("") != nil {
		t.Fatal("want no entries out of no output")
	}
}

// The window is the prompt bound: `limit.input` where the metadata names one,
// which is what opencode's own compaction check measures a turn against and
// what copilot's CLI calls max_prompt_tokens, else `limit.context`, else
// unknown. A zero input reads as none, the way opencode reads it.
func TestTheWindowIsThePromptBound(t *testing.T) {
	cases := []struct {
		name  string
		block string
		want  int
	}{
		{"input below the context", `{"limit": {"context": 200000, "input": 160000, "output": 32000}}`, 160_000},
		{"context alone", `{"limit": {"context": 262144, "output": 32768}}`, 262_144},
		{"neither", `{"limit": {"output": 32768}}`, 0},
		{"no limit at all", `{"id": "x"}`, 0},
		{"zero input", `{"limit": {"context": 200000, "input": 0}}`, 200_000},
		{"not json", `{"limit": `, 0},
	}
	for _, c := range cases {
		var entry modelEntry
		if entry.read(c.block); entry.Window != c.want {
			t.Fatalf("%s: want %d, got %d", c.name, c.want, entry.Window)
		}
	}
}

// The plain list, one provider/model per line as 1.18.30 printed it, reads
// the same way with every bound unknown, so a CLI that prints no metadata
// still fills the selects. Everything that is not a name is dropped: a blank
// line, a warning printed on the way, a name no turn could carry.
func TestTheModelListReadsOneNamePerLine(t *testing.T) {
	entries := parseModelList("opencode/big-pickle\n\ngithub-copilot/claude-haiku-4.5\nWARN some warning text\n  github-copilot/gpt-5.4-mini  \nnot a model at all\n")
	var names []string
	for _, entry := range entries {
		if entry.Window != 0 {
			t.Fatalf("want no bound without metadata, got %+v", entry)
		}
		names = append(names, entry.Name)
	}
	if strings.Join(names, ",") != "opencode/big-pickle,github-copilot/claude-haiku-4.5,github-copilot/gpt-5.4-mini" {
		t.Fatalf("want the provider/model lines alone, got %v", names)
	}
}

// The window is read off the same cache the names come from: nothing before
// the first fetch came back, which also starts it, then the bound the
// metadata named, zero for a name the list does not hold and for a model
// whose metadata named none.
func TestTheWindowIsReadOffTheSameList(t *testing.T) {
	c := &Coder{modelCache: coder.NewModelList(modelListTTL, func(context.Context) ([]modelEntry, error) {
		return []modelEntry{{Name: "opencode/big-pickle", Window: 160_000}, {Name: "opencode/no-bound"}}, nil
	})}
	if got := c.modelWindow("opencode/big-pickle"); got != 0 {
		t.Fatalf("want nothing while the first fetch runs, got %d", got)
	}
	waitFetched(t, c)
	if got := c.modelWindow("opencode/big-pickle"); got != 160_000 {
		t.Fatalf("want the bound the metadata named, got %d", got)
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
