package web

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/marein/dev-cockpit/internal/assistant"
	"github.com/marein/dev-cockpit/internal/coder"
	coderclaude "github.com/marein/dev-cockpit/internal/coder/claude"
	"github.com/marein/dev-cockpit/internal/config"
	"github.com/marein/dev-cockpit/internal/ollama"
	"github.com/marein/dev-cockpit/internal/share"
	"github.com/marein/dev-cockpit/internal/tmux"
)

// ringCoder is a claude that compacts and takes low, high and max, its model
// lean no level.
type ringCoder struct{}

func (ringCoder) Available() []assistant.CoderInfo {
	return []assistant.CoderInfo{{ID: "claude", Label: "Claude", Runner: compactTurnRunner{}, CheckEffort: leveledCheck}}
}

// ringGuests is writeGuests on ringCoder with the claude of the cockpit, whose
// list of models every assistant picks from.
func ringGuests(t *testing.T) *writeGuests {
	t.Helper()
	w := newWriteGuests(t)
	stateDir := w.s.cfg.StateDir
	assistants, workspace, err := assistant.New(stateDir, ringCoder{}, assistant.Cockpit{StateDir: stateDir})
	if err != nil {
		t.Fatal(err)
	}
	w.s.assistants, w.s.workspace = assistants, workspace
	w.s.ollama = ollama.New(w.s.settings, "http://127.0.0.1:1/catalog", "")
	claude := coderclaude.New(t.TempDir(), "", w.s.settings, w.s.ollama)
	w.s.coders = []*coder.Manager{coder.NewManager(config.Config{}, tmux.New(), claude, w.s.projects)}
	return w
}

func (w *writeGuests) picks(t *testing.T, id string) assistant.ModelPicks {
	t.Helper()
	inst, err := w.s.assistants.Get(id)
	if err != nil {
		t.Fatal(err)
	}
	return inst.ModelPicks()
}

// A guest who may write has the owner's ring and menu under the link's
// address, and picks for this assistant alone: a name they type enters no list
// every assistant picks from, not through a later save of the owner's either.
func TestAGuestPicksTheModelsOfTheirAssistantAlone(t *testing.T) {
	w := ringGuests(t)
	page := w.page(w.token)
	base := sharePathPrefix + w.token + "/assistants/" + w.id
	for _, want := range []string{`<dc-assistant-picks class="dropdown flex-shrink-0" assistant-id="` + w.id + `" post-url="` + base + `"`, "data-assistant-ring", `name="check_model"`, `name="trigger_effort"`, "data-assistant-compact-ready"} {
		if !strings.Contains(page, want) {
			t.Fatalf("the page with Write lacks %s", want)
		}
	}
	if other := w.guest(sharePathPrefix + w.token + "/assistants/" + w.other).Body.String(); strings.Contains(other, "data-assistant-ring") || strings.Contains(other, "<dc-assistant-picks") {
		t.Fatal("the assistant without Write shows its ring")
	}

	rec := w.act(w.token, "form", "model", "model", "my-own-model", "effort", "high", "title", "mine")
	var answer struct {
		Saved   bool
		Message string
		Models  assistant.ModelPicks
	}
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &answer) != nil || !answer.Saved || answer.Models.Chat != "my-own-model" || answer.Models.ChatEffort != "high" || answer.Message == "" {
		t.Fatalf("the pick = %d %s", rec.Code, rec.Body.String())
	}
	if got := w.picks(t, w.id); got.Chat != "my-own-model" || got.ChatEffort != "high" || got.Check != "" {
		t.Fatalf("the picks are %+v", got)
	}
	if got := w.picks(t, w.other); got.Chat != "" {
		t.Fatalf("the other assistant's picks are %+v", got)
	}
	listed := func(name string) bool {
		return slices.ContainsFunc(w.s.coderModelRepository("claude").List(), func(m coder.Model) bool { return m.Name == name })
	}
	if listed("my-own-model") {
		t.Fatal("a guest's name entered the coder's list")
	}
	if rec := w.post("/assistants/"+w.id, map[string][]string{"form": {"model"}, "model": {"my-own-model"}, "check_model": {"the-owners"}}); rec.Code != http.StatusSeeOther {
		t.Fatalf("the owner's save = %d %s", rec.Code, rec.Body.String())
	}
	if listed("my-own-model") || !listed("the-owners") {
		t.Fatal("the owner's save remembers the guest's name or not their own")
	}

	refused(t, "a level the coder does not take", w.act(w.token, "form", "model", "check_effort", "xhigh"), http.StatusBadRequest, "Checks: The effort is one of low, high, max.")
	refused(t, "a model without levels", w.act(w.token, "form", "model", "model", "lean"), http.StatusBadRequest, "Chat: lean takes no effort level.")
	refused(t, "a name that is none", w.act(w.token, "form", "model", "model", "-x"), http.StatusBadRequest, "A model name cannot start with a dash, a CLI would read it as an option.")
	if len(w.news) != 0 {
		t.Fatalf("a pick rang %+v", w.news)
	}
}

// A guest compacts under the owner's rules, and the grant is read once the
// request is in for this like for every write.
func TestAGuestCompactsUnderTheOwnersRules(t *testing.T) {
	w := ringGuests(t)
	_, both := w.linkOf(t, "Bert", []share.Resource{{Kind: share.KindAssistant, Target: w.other, Permissions: []share.Permission{share.Write}}})
	refused(t, "before the first answer", w.guestSend(w.request(both, w.other, map[string][]string{"form": {"compact"}})), http.StatusBadRequest, "There is nothing to compact before the first answer.")
	if rec := w.act(w.token, "form", "compact"); rec.Code != http.StatusOK {
		t.Fatalf("the compaction = %d %s", rec.Code, rec.Body.String())
	}
	for until := time.Now().Add(10 * time.Second); time.Now().Before(until) && !w.idle(); time.Sleep(20 * time.Millisecond) {
	}
	thread := w.messages(t, w.id)
	if last := thread[len(thread)-1]; last.Compact == nil || last.Compact.Outcome != assistant.CompactApplied || len(w.news) != 0 {
		t.Fatalf("the compaction ended as %+v, news %+v", last, w.news)
	}
	local := w.request(w.token, w.id, map[string][]string{"form": {"compact"}})
	if rec := w.guestSend(local.WithContext(context.WithValue(local.Context(), localCallKey, true))); rec.Code != http.StatusForbidden {
		t.Fatalf("the local socket = %d", rec.Code)
	}

	if err := w.s.shares.Apply(w.sh.ID, share.Change{Grants: []share.Resource{{Kind: share.KindAssistant, Target: w.id}}}); err != nil {
		t.Fatal(err)
	}
	for _, form := range []string{"model", "compact"} {
		refused(t, form+" after Write went", w.act(w.token, "form", form, "model", "opus"), http.StatusForbidden, "The link does not let you write to this assistant.")
	}
	if got := w.picks(t, w.id); got.Chat != "" || len(w.messages(t, w.id)) != len(thread) {
		t.Fatalf("a refused write changed something: %+v", got)
	}
}

// The picks reach a guest's stream while the link grants Write, asked for each
// frame, and the context's size and the turn's model reach none.
func TestThePicksReachAGuestsStreamUnderWriteAlone(t *testing.T) {
	w := ringGuests(t)
	inst, err := w.s.assistants.Get(w.id)
	if err != nil {
		t.Fatal(err)
	}
	frames := w.s.guestFrames(&guest{share: w.sh, base: sharePathPrefix + w.token})
	picks := assistant.ModelPicks{Assistant: w.id, Chat: "opus"}
	ev := assistant.StreamEvent{Kind: assistant.FrameModels, Models: &picks}
	if got, ok := frames(inst, ev); !ok || got.Models == nil || got.Models.Chat != "opus" {
		t.Fatalf("the picks under Write = %+v %v", got, ok)
	}
	other, err := w.s.assistants.Get(w.other)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := frames(other, ev); ok {
		t.Fatal("the picks of the assistant without Write reached the guest")
	}
	if got, ok := frames(inst, assistant.StreamEvent{Kind: assistant.FrameEnd, MessageID: "m", Context: 42, Model: "opus"}); !ok || got != (assistant.StreamEvent{Kind: assistant.FrameEnd, MessageID: "m"}) {
		t.Fatalf("the end frame reads %+v", got)
	}
	if err := w.s.shares.Apply(w.sh.ID, share.Change{Grants: []share.Resource{{Kind: share.KindAssistant, Target: w.id}}}); err != nil {
		t.Fatal(err)
	}
	if _, ok := frames(inst, ev); ok {
		t.Fatal("the picks reached a stream whose grant is gone")
	}
	if err := w.s.shares.Revoke(w.sh.ID); err != nil {
		t.Fatal(err)
	}
	if _, ok := frames(inst, ev); ok {
		t.Fatal("the picks reached a stream whose link is gone")
	}
}
