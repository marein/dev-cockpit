package assistant

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/marein/dev-cockpit/internal/approval"
	"github.com/marein/dev-cockpit/internal/clirun"
	"github.com/marein/dev-cockpit/internal/statefile"
)

// inputEntry is one event a condition read, with its keys in order.
type inputEntry struct {
	keys   []string
	fields map[string]any
}

func readInput(t *testing.T, raw string) []inputEntry {
	t.Helper()
	var input map[string]json.RawMessage
	if err := json.Unmarshal([]byte(raw), &input); err != nil || len(input) > 2 || len(input) == 2 && input["lastRun"] == nil {
		t.Fatalf("the input is no object with the events and lastRun: %v\n%s", err, raw)
	}
	var list []json.RawMessage
	if err := json.Unmarshal(input["events"], &list); err != nil {
		t.Fatalf("the events are no list: %v\n%s", err, raw)
	}
	var out []inputEntry
	for _, item := range list {
		var e inputEntry
		if err := json.Unmarshal(item, &e.fields); err != nil {
			t.Fatal(err)
		}
		dec := json.NewDecoder(strings.NewReader(string(item)))
		_, _ = dec.Token()
		for dec.More() {
			key, _ := dec.Token()
			var skip json.RawMessage
			_ = dec.Decode(&skip)
			e.keys = append(e.keys, key.(string))
		}
		if !slices.Equal(e.keys[:3], []string{"type", "time", "headline"}) {
			t.Errorf("an event opens with %v", e.keys)
		}
		out = append(out, e)
	}
	return out
}

func (e inputEntry) want(t *testing.T, want map[string]any) {
	t.Helper()
	for key, value := range want {
		got, _ := json.Marshal(e.fields[key])
		expected, _ := json.Marshal(value)
		if _, ok := e.fields[key]; !ok || string(got) != string(expected) {
			t.Errorf("%s of %v is %s, want %s", key, e.fields["type"], got, expected)
		}
	}
}

// Every source hands its fields through the window and a restart to the
// condition, whatever the headline and the text of its event say.
func TestAConditionReadsWhatEachSourceKnows(t *testing.T) {
	f := newEventFixture(t)
	f.create(t)
	f.reactor.SetCoderNamer(func(string) (string, string, string) { return "shop-coder", "shop", "codex" })
	ids := map[string]string{}
	for _, event := range []string{"job-closed", "coder-news", "compose-ended", "forge-pipeline-ended", "forge-review-comment", "cron"} {
		spec := TriggerSpec{Event: event, Batch: time.Minute, BatchSet: true}
		if strings.HasPrefix(event, "forge") {
			spec.Project = "shop"
		}
		if event == "cron" {
			spec.Spec, spec.Timezone = "30 12 * * *", "Europe/Berlin"
		}
		ids[event] = f.conditioned(t, spec, "cat > "+event+".json").ID
	}

	created := f.clock.now()
	job := Job{Owner: f.owner.ID, Terminal: "term-j", Name: "readme", Project: "shop", CoderID: "claude", Task: "write it", DoneWhen: "it stands", Wakes: 3, State: JobBlocked, Note: "short", CreatedAt: created, UpdatedAt: created.Add(time.Second), ClosedAt: created.Add(time.Second)}
	f.reactor.jobs.Of(f.owner.ID).Save(job)
	f.svc.recordWake(job, statefile.NewID(), VerdictBlocked, "the whole <report>", ModelPick{})
	f.reactor.Coder("term-c", CoderKindAsks, "entry")
	f.svc.RecordCompose(ComposeReport{Owner: f.owner.ID, Run: "run-1", Project: "shop", Stack: "api", Action: "Compose up", CommandLine: "docker compose up -d", Dir: "/p/shop/api", URL: "/runs/run-1", Failed: true, Reason: "exit 1", Exited: true, Exit: 1, Output: "no image"})
	f.svc.RecordApproval(ApprovalReport{ID: "a1", Owner: f.owner.ID, What: "Compose down on api in shop", Outcome: approval.Outcome{Verdict: approval.Declined, Text: "You said no."}, Event: ComposeApprovalEvent,
		Compose: &ComposeReport{Project: "shop", Stack: "api", Action: "Compose down", CommandLine: "docker compose down", Dir: "/p/shop/api"}})
	repository := ForgeRepository{Kind: "gitlab", Host: "git.example.com:8443", Path: "team/shop", URL: "https://git.example.com:8443/team/shop"}
	change := ChangeRequest{Number: 12, Noun: "merge request", Ref: "!12", Title: "Fix", State: "open", Target: "main", URL: "https://git/12"}
	f.reactor.Pipeline(PipelineReport{Kind: PipelineKindCanceled, Project: "shop", Branch: "fix", Head: "c0", Forge: "GitLab", Repository: repository, ID: "6"})
	f.reactor.Pipeline(PipelineReport{Kind: PipelineKindFailed, Project: "shop", Branch: "fix", Head: "c1", Forge: "GitLab", Repository: repository, ID: "7", URL: "https://git/p/7", Change: &change, Failing: []FailedJob{{Name: "unit", Stage: "test", URL: "https://git/j/1"}}})
	f.reactor.ReviewComment(ReviewReport{Note: "33", Project: "shop", Branch: "fix", Head: "c1", Forge: "GitLab", Repository: repository, Change: change, Author: "alice", Body: "Why?", URL: "https://git/n/33", Written: created.Add(-time.Minute), Path: "a.go", Line: 4, Side: "new", Quote: "a := 1", Reply: true, Opener: "bob", Thread: "d1", Resolvable: true})
	f.clock.advance(time.Hour)
	f.reactor.mu.Lock()
	for _, trigger := range f.reactor.ListOf(f.owner.ID) {
		if trigger.Source == EventCron {
			f.reactor.triggers.Of(f.owner.ID).Update(trigger.ID, func(s *Trigger) bool { s.NextAt = created.Add(30 * time.Minute); return true })
		}
	}
	f.reactor.mu.Unlock()

	f = f.restart(t)
	f.reactor.Tick()
	read := map[string][]inputEntry{}
	for event, id := range ids {
		if after := f.waitAnswered(t, id); after.ConditionRun.Outcome != ConditionNotMet {
			t.Fatalf("%s: %+v", event, after.ConditionRun)
		}
		read[event] = readInput(t, waitFile(t, f.workspace(t, event+".json")))
	}
	count := map[string]int{"compose-ended": 2, "forge-pipeline-ended": 2}
	for event, list := range read {
		if want := max(count[event], 1); len(list) != want {
			t.Fatalf("%s reads %d events, want %d", event, len(list), want)
		}
	}

	at := func(when time.Time) string { return when.Format(time.RFC3339) }
	where := map[string]any{"forge": "gitlab", "host": "git.example.com:8443", "repository": "team/shop", "repositoryUrl": repository.URL, "project": "shop", "branch": "fix"}
	mr := map[string]any{"number": 12, "ref": "!12", "title": "Fix", "state": "open", "draft": false, "target": "main", "url": "https://git/12"}
	read["job-closed"][0].want(t, map[string]any{"type": "job-blocked", "time": at(job.ClosedAt), "name": "readme", "project": "shop", "result": "blocked", "report": "the whole <report>", "task": "write it", "doneWhen": "it stands", "terminal": "term-j", "coder": "claude", "assistant": f.owner.ID, "checks": 3, "steeredAt": at(created)})
	read["coder-news"][0].want(t, map[string]any{"type": "coder-news", "name": "shop-coder", "project": "shop", "signal": "asks", "terminal": "term-c", "coder": "codex"})
	read["compose-ended"][0].want(t, map[string]any{"type": "compose-failed", "project": "shop", "stack": "api", "command": "Compose up", "commandLine": "docker compose up -d", "directory": "/p/shop/api", "result": "failed", "reason": "exit 1", "exit": 1, "output": "no image", "links": []any{}, "run": "run-1", "page": "/runs/run-1", "startedBy": f.owner.ID, "cancelledByUser": false})
	read["compose-ended"][1].want(t, map[string]any{"type": "compose-declined", "project": "shop", "stack": "api", "command": "Compose down", "result": "declined", "reason": "You said no.", "exit": nil, "run": "", "startedBy": f.owner.ID})
	read["forge-pipeline-ended"][0].want(t, map[string]any{"type": "forge-pipeline-ended", "status": "canceled", "changeRequest": nil, "failedJobs": []any{}})
	read["forge-pipeline-ended"][1].want(t, where)
	read["forge-pipeline-ended"][1].want(t, map[string]any{"type": "forge-pipeline-failed", "commit": "c1", "changeRequest": mr, "pipeline": "7", "url": "https://git/p/7", "status": "failed", "failedJobs": []any{map[string]any{"name": "unit", "stage": "test", "url": "https://git/j/1"}}})
	read["forge-review-comment"][0].want(t, where)
	read["forge-review-comment"][0].want(t, map[string]any{"type": "forge-review-comment", "changeRequest": mr, "note": "33", "url": "https://git/n/33", "writtenAt": at(created.Add(-time.Minute)), "author": "alice", "text": "Why?", "file": "a.go", "line": 4, "side": "new", "quote": "a := 1", "outdated": false,
		"thread": map[string]any{"id": "d1", "reply": true, "opener": "bob", "resolved": false, "resolvable": true}})
	read["cron"][0].want(t, map[string]any{"type": "cron", "time": "2026-09-18T10:30:00Z", "schedule": "30 12 * * *", "timezone": "Europe/Berlin", "localTime": "2026-09-18T12:30:00+02:00"})

	for event, entries := range read {
		option, _ := ParseEventOption(event)
		example := readInput(t, ConditionExample(option))
		if len(example) != 1 {
			t.Fatalf("the example of %s holds %d events", event, len(example))
		}
		for _, entry := range entries {
			if got, want := fieldsOf(example[0].fields), fieldsOf(entry.fields); got != want {
				t.Errorf("the example of %s has the fields\n%s, a real event\n%s", event, got, want)
			}
		}
	}
}

func fieldsOf(entry map[string]any) string {
	return strings.Join(slices.Sorted(maps.Keys(entry)), " ")
}

func TestEveryEventHasAnExampleOfItsKind(t *testing.T) {
	for _, option := range EventOptions {
		if ConditionExample(option) == "" {
			t.Errorf("%s has no example", option.Name())
			continue
		}
		list := readInput(t, ConditionExample(option))
		if !strings.HasPrefix(ConditionExample(option), "{\n  \"lastRun\": \"2026-02-27T07:59:59Z\",\n  \"events\": [") {
			t.Errorf("the example of %s opens with %.80s", option.Name(), ConditionExample(option))
		}
		if len(list) != 1 {
			t.Fatalf("the example of %s holds %d events", option.Name(), len(list))
		}
		kind, err := ParseEventOption(fmt.Sprint(list[0].fields["type"]))
		if err != nil || kind.Source != option.Source || (kind.Kind != option.Kind && umbrellaKind(kind.Source, kind.Kind) != option.Kind) {
			t.Errorf("the example of %s is a %v", option.Name(), list[0].fields["type"])
		}
	}
}

func TestTheScriptAFormStartsOnRuns(t *testing.T) {
	condition, err := cleanCondition(Condition{Script: ConditionScriptStart})
	if err != nil || condition.Script != ConditionScriptStart {
		t.Fatalf("it is stored as %+v, %v", condition, err)
	}
	path := filepath.Join(t.TempDir(), "script")
	if err := clirun.SaveScript(path, condition.Script); err != nil {
		t.Fatal(err)
	}
	var errs bytes.Buffer
	if err := clirun.RunScript(t.Context(), clirun.Script{Path: path, Dir: t.TempDir(), Env: os.Environ(), Stdin: bytes.NewReader(conditionInput(Trigger{}, nil)), Stdout: io.Discard, Stderr: &errs, Timeout: time.Minute}); err != nil || errs.Len() > 0 {
		t.Errorf("it ended with %v and said %q", err, errs.String())
	}
}

// A window that ran full counts what it had no room for, and the condition
// reads each of those by its headline, with how often it came.
func TestAConditionReadsWhatAFullWindowCounted(t *testing.T) {
	f := newEventFixture(t)
	f.create(t)
	trigger := f.conditioned(t, TriggerSpec{Event: "coder-news", Batch: time.Minute, BatchSet: true}, "cat >> seen")
	for i := range 40 {
		f.reactor.Publish(coderNews(fmt.Sprint("term-", i)))
	}
	for range 5 {
		f.clock.advance(time.Second)
		f.reactor.Publish(coderNews("busy"))
	}
	last := f.clock.now()
	f.clock.advance(time.Hour)
	f.reactor.Tick()
	waitFor(t, "both turns", func() bool {
		now, _ := f.reactor.Get(trigger.ID)
		return !now.busy() && now.Held() == 0
	})
	turns := strings.Split(strings.TrimSpace(waitFile(t, f.workspace(t, "seen"))), "\n")
	if len(turns) != 2 {
		t.Fatalf("%d turns were checked, want 2", len(turns))
	}
	first := readInput(t, turns[0])
	if len(first) != 21 || len(readInput(t, turns[1])) != 20 {
		t.Fatalf("the turns read %d and %d entries", len(first), len(readInput(t, turns[1])))
	}
	first[20].want(t, map[string]any{"type": "coder-news", "time": last.Format(time.RFC3339), "headline": "Coder ended its turn: busy", "count": 5})
}

func TestAConditionReadsEventsOfTheReleaseBefore(t *testing.T) {
	const id = "8376889dfe7bd5d0"
	f := newEventFixture(t)
	f.create(t)
	at := f.clock.now()
	f.oldRelease(t, []map[string]any{{
		"id": id, "source": EventForge, "kind": PipelineKindEnded, "project": "shop", "task": "x", "batchSeconds": 0,
		"state": TriggerStanding, "createdAt": at, "updatedAt": at, "batchDue": at.Add(time.Minute),
		"pending": []map[string]any{
			{"id": "p1", "source": EventForge, "kind": PipelineKindFailed, "time": at, "headline": "Pipeline failed: fix in shop", "body": "The text.", "project": "shop", "branch": "fix"},
			{"source": EventForge, "time": at, "headline": "3 more events", "body": "- 3 times: x", "folded": []map[string]any{{"headline": "Pipeline skipped: fix in shop", "count": 3}}},
		},
	}}, nil)
	f = f.restart(t)
	f.edit(t, id, TriggerSpec{Condition: scripted("cat > seen"), ConditionSet: true})
	f.clock.advance(time.Hour)
	f.reactor.Tick()
	f.waitAnswered(t, id)
	list := readInput(t, waitFile(t, f.workspace(t, "seen")))
	if len(list) != 2 {
		t.Fatalf("the condition read %d events, want 2", len(list))
	}
	list[0].want(t, map[string]any{"type": "forge-pipeline-failed", "time": at.Format(time.RFC3339), "headline": "Pipeline failed: fix in shop", "text": "The text.", "project": "shop", "branch": "fix"})
	list[1].want(t, map[string]any{"type": "forge-pipeline-ended", "headline": "Pipeline skipped: fix in shop", "count": 3})
}
