package assistant

import (
	"bytes"
	"encoding/json"
	"time"

	"github.com/marein/dev-cockpit/internal/approval"
)

// ConditionScriptStart is the script a form starts on. It runs as it stands.
const ConditionScriptStart = `#!/usr/bin/env bash
set -euo pipefail
# Starts the task when the disk is more than 80% full.
# The events come as JSON on stdin. This prints their headlines:
# jq -r '.events[] | .headline'
used=$(df -P . | awk 'NR == 2 { print $5 + 0 }')

if [ "$used" -gt 80 ]; then
  echo "The disk is $used% full."
fi
`

// ConditionExample is what a condition reads for one made up event of that
// kind, indented for a person. The event comes from the function that makes the
// real ones and the object from conditionInput, so the example has the fields a
// script gets. A kind that covers several shows one of them.
func ConditionExample(option EventOption) string {
	ev, ok := exampleEvent(option)
	if !ok {
		return ""
	}
	var out bytes.Buffer
	if err := json.Indent(&out, bytes.TrimSpace(conditionInput(Trigger{LastRun: exampleAt.AddDate(0, 0, -3)}, []CockpitEvent{ev.written()})), "", "  "); err != nil {
		return ""
	}
	return out.String()
}

// exampleAt is a Monday, so the last run of the example's schedule is three
// days before it.
var exampleAt = time.Date(2026, time.March, 2, 8, 0, 0, 0, time.UTC)

func exampleEvent(option EventOption) (CockpitEvent, bool) {
	at := exampleAt
	switch option.Source {
	case EventCron:
		return cronEvent(Trigger{Spec: "0 9 * * 1-5", Timezone: "Europe/Berlin"}, at), true
	case EventJob:
		state := JobState(option.Kind)
		if option.Kind == JobKindClosed {
			state = JobDone
		}
		return jobEventWith(exampleJob(state, at))
	case EventCoder:
		return coderEvent(coderFacts{Name: "Fix the login", Project: "shop", Signal: CoderKindEnded, Terminal: exampleTerminal, Coder: "claude"}, at), true
	case EventCompose:
		return exampleCompose(option.Kind, at), true
	case EventForge:
		switch option.Kind {
		case ReviewKindComment:
			return reviewEvent(exampleReview(at), at), true
		case PipelineKindSucceeded, PipelineKindFailed, PipelineKindEnded:
			return pipelineEvent(examplePipeline(option.Kind), at), true
		}
	}
	return CockpitEvent{}, false
}

const (
	exampleTerminal   = "5b1f0c1e-8a55-4c0e-9f0d-2f6f3c1f7a10"
	exampleAssistant  = "0d9c7f52-6a34-4f0b-8a1e-7b1c5f2e9d43"
	exampleRepository = "https://gitlab.example.com/acme/shop"
	exampleCommit     = "4e1f0b7c2d9a86355f1c0e7ab34d28f69c5e7a10"
)

func exampleJob(state JobState, at time.Time) (Job, string) {
	report := "The login works again, all tests pass."
	switch state {
	case JobBlocked:
		report = "The tests need a password I do not have."
	case JobExpired:
		report = "The tests still fail."
	}
	return Job{
		Terminal:  exampleTerminal,
		Name:      "Fix the login",
		Project:   "shop",
		CoderID:   "claude",
		Owner:     exampleAssistant,
		Task:      "Find out why the login fails and fix it.",
		DoneWhen:  "All tests pass.",
		State:     state,
		Wakes:     3,
		CreatedAt: at.Add(-time.Hour),
		ClosedAt:  at,
	}, report
}

func exampleCompose(kind string, at time.Time) CockpitEvent {
	report := ComposeReport{
		Owner:       exampleAssistant,
		Project:     "shop",
		Action:      "Up",
		CommandLine: "docker compose up -d",
		Dir:         "/home/me/projects/shop",
	}
	if kind == ComposeKindDeclined {
		report.Reason = "The user denied it."
		asked := ApprovalReport{What: "Up in shop", Outcome: approval.Outcome{Verdict: approval.Declined}}
		return composeEvent(report, CockpitEvent{Kind: kind, Time: at, Headline: approvalHeadline(asked)})
	}
	report.Run, report.Exited = "b7d2f4a9", true
	report.URL = "/projects/shop/docker/runs/" + report.Run
	if kind == ComposeKindFailed {
		report.Failed, report.Exit, report.Reason = true, 1, "exit status 1"
		report.Output = "Error response from daemon: port is already allocated"
	} else {
		report.Output = "Container shop-web-1  Started"
		report.Links = []ComposeLink{{Address: "shop.localhost", URL: "http://shop.localhost"}}
	}
	return composeEvent(report, CockpitEvent{Kind: report.Kind(), Time: at, Headline: composeHeadline(report)})
}

func examplePipeline(kind string) PipelineReport {
	change := exampleChange()
	report := PipelineReport{
		Kind:       kind,
		Project:    "shop",
		Branch:     "fix-login",
		Head:       exampleCommit,
		Repository: exampleForge(),
		ID:         "4711",
		URL:        exampleRepository + "/-/pipelines/4711",
		Change:     &change,
	}
	if kind == PipelineKindEnded {
		report.Kind = PipelineKindFailed
	}
	if report.Kind == PipelineKindFailed {
		report.Failing = []FailedJob{{Name: "unit", Stage: "test", URL: exampleRepository + "/-/jobs/815"}}
	}
	return report
}

func exampleReview(at time.Time) ReviewReport {
	return ReviewReport{
		Note:       "1302",
		Project:    "shop",
		Branch:     "fix-login",
		Repository: exampleForge(),
		Head:       exampleCommit,
		Change:     exampleChange(),
		Written:    at.Add(-time.Minute),
		Author:     "alice",
		Body:       "Can this be nil?",
		URL:        exampleRepository + "/-/merge_requests/12#note_1302",
		Path:       "src/login.go",
		Line:       42,
		Side:       "new",
		Thread:     "6a9c1750b37d",
		Resolvable: true,
	}
}

func exampleForge() ForgeRepository {
	return ForgeRepository{Kind: "gitlab", Host: "gitlab.example.com", Path: "acme/shop", URL: exampleRepository}
}

func exampleChange() ChangeRequest {
	return ChangeRequest{Number: 12, Noun: "merge request", Ref: "!12", Title: "Fix the login", State: "open", Target: "main", URL: exampleRepository + "/-/merge_requests/12"}
}
