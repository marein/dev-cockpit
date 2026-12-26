package cli

import (
	"fmt"
	"io"
	"net/url"
	"os"
	"strings"

	"github.com/marein/dev-cockpit/internal/assistant"
	"github.com/marein/dev-cockpit/internal/localapi"
	"github.com/marein/dev-cockpit/internal/plaintext"
	"github.com/spf13/cobra"
)

// conditionHelp is what `trigger-new --help` says about a condition: what
// comes in, what goes out, and the one trap of every shell script.
var conditionHelp = "`--condition-script <file>` runs a script that decides whether the task starts. A no costs no AI turn. " +
	"The script runs once per turn, after the batch window, in the directory and the environment of the " +
	"task, `./cockpit` included, at most " + fmt.Sprintf("%.0f", assistant.ConditionTimeout.Seconds()) + " seconds. Its first line names the interpreter, like #!/usr/bin/env bash.\n" +
	"In: a JSON object on stdin. Its `events` is always a list, also for one event: `jq -r '.events[] | .headline'`. " +
	"`lastRun` is just before the last run began whose task finished without an error, in UTC like 2026-12-25T10:00:00Z, and missing before the first one. " +
	"A task that breaks off leaves `lastRun` as it was, so the next run can find the same things again. " +
	"A task that starts something should check first whether it is there. " +
	"New fields may be added, so a script should ignore what it does not know. " +
	"Each event starts with `type`, the event's name here, `time` and `headline`. Then come\n" +
	"  job: name, project, result, report, task, doneWhen, terminal, coder, assistant, checks, steeredAt\n" +
	"  coder: name, project, signal (ended, asks or deleted), terminal, coder\n" +
	"  compose: project, stack, command, commandLine, directory, result, reason, exit, output, links, run, page, startedBy, cancelledByUser\n" +
	"  pipeline: forge (github or gitlab), host, repository, repositoryUrl, project, branch, commit, changeRequest, pipeline, url, status, failedJobs\n" +
	"  review comment: the same up to changeRequest, then note, url, writtenAt, author, text, file, line, side, quote, outdated, thread\n" +
	"  cron: schedule, timezone, localTime\n" +
	"Events a full window only counted come as one entry per headline with a `count` instead of these fields. " +
	"An event stored by an older version has a `text` instead.\n" +
	"Out: exit 0 with text starts the task, which reads the text. Exit 0 without text, or with NOTHING as the " +
	"first line, does not start it. Any other exit is a failure: the task does not start, and the user gets one message " +
	"with the end of stderr, the next one only after the condition worked again or was changed. " +
	"Start a bash script with `set -euo pipefail`, or a command that fails in it looks like nothing to report. " +
	"`grep` exits 1 when it finds nothing, which then counts as a failure too, so write `grep ... || true`.\n" +
	"`--condition-ai \"<question>\"` asks an AI instead. The AI reads the same JSON and has the " +
	"directory and the rights of the task. Its answer counts like the text of a script, an error of the " +
	"model or the coder is a failure. `--condition-model` and `--condition-effort` pick what it runs on. With a cheap model a no costs " +
	"little. Without them it runs on what the task runs on.\n" +
	"A `--once` trigger stands until its condition lets the task start. `trigger-condition-show` prints the script or the question."

// A flag of its own for each kind of condition, --condition takes one away.
const (
	conditionFlag       = "condition-script"
	conditionAIFlag     = "condition-ai"
	conditionModelFlag  = "condition-model"
	conditionEffortFlag = "condition-effort"
)

// conditionFields are the fields of the condition a call names, none where it
// names none. The script is read here, where its path means something, and its
// content is what is stored.
func conditionFields(in io.Reader, a triggerArgs, named func(string) bool) (url.Values, error) {
	fields := url.Values{}
	if named("condition") {
		if kind := strings.TrimSpace(a.condition); kind != assistant.ConditionNone {
			return nil, fmt.Errorf("--condition takes only %s. Use --%s for a script and --%s for an AI.", assistant.ConditionNone, conditionFlag, conditionAIFlag)
		}
		for _, flag := range []string{conditionFlag, conditionAIFlag, conditionModelFlag, conditionEffortFlag} {
			if named(flag) {
				return nil, fmt.Errorf("Pass --condition %s or --%s, not both.", assistant.ConditionNone, flag)
			}
		}
		fields.Set("condition", assistant.ConditionNone)
		return fields, nil
	}
	if named(conditionFlag) && named(conditionAIFlag) {
		return nil, fmt.Errorf("A trigger takes one condition, pass --%s or --%s.", conditionFlag, conditionAIFlag)
	}
	if !named(conditionFlag) {
		return aiFields(a, named)
	}
	if named(conditionModelFlag) || named(conditionEffortFlag) {
		return nil, fmt.Errorf("--%s and --%s belong to --%s, a script takes neither.", conditionModelFlag, conditionEffortFlag, conditionAIFlag)
	}
	if len(a.scripts) != 1 {
		return nil, fmt.Errorf("A trigger takes one condition, pass --%s once.", conditionFlag)
	}
	if a.scripts[0] != "-" {
		file, err := os.Open(a.scripts[0])
		if err != nil {
			return nil, err
		}
		defer file.Close()
		in = file
	}
	script, err := io.ReadAll(io.LimitReader(in, assistant.MaxConditionScriptBytes+1))
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(string(script)) == "" {
		return nil, fmt.Errorf("The script is empty. --condition %s removes the condition.", assistant.ConditionNone)
	}
	fields.Set("condition", assistant.ConditionScript)
	fields.Set("conditionScript", string(script))
	return fields, nil
}

// aiFields are the fields of an AI condition. A model or an effort alone moves
// the one the trigger has.
func aiFields(a triggerArgs, named func(string) bool) (url.Values, error) {
	fields := url.Values{}
	if named(conditionAIFlag) {
		if len(a.questions) != 1 {
			return nil, fmt.Errorf("A trigger takes one condition, pass --%s once.", conditionAIFlag)
		}
		if strings.TrimSpace(a.questions[0]) == "" {
			return nil, fmt.Errorf("The question is empty. --condition %s removes the condition.", assistant.ConditionNone)
		}
		fields.Set("condition", assistant.ConditionAI)
		fields.Set("conditionQuestion", a.questions[0])
	}
	if named(conditionModelFlag) {
		fields.Set("conditionModel", modelField(a.conditionModel))
	}
	if named(conditionEffortFlag) {
		fields.Set("conditionEffort", modelField(a.conditionEffort))
	}
	return fields, nil
}

func newTriggerConditionShowCommand(opts *inspectOptions) *cobra.Command {
	return &cobra.Command{
		Use:   "trigger-condition-show <id>",
		Short: "Print the condition of a trigger",
		Long: "Print the script or the question of a trigger's condition and nothing else, as `--condition-script` and " +
			"`--condition-ai` take it. Fails for a trigger without a condition. `trigger-list` shows what an AI runs on, " +
			"the last result and when the condition ran. Reads only, changes nothing.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			client, err := localapi.Dial(opts.stateDir, opts.assistantID)
			if err != nil {
				return err
			}
			answer, err := client.GetJSON("/assistants/triggers/"+url.PathEscape(strings.TrimSpace(args[0]))+"/condition", inputTimeout)
			if err != nil {
				return err
			}
			text, _ := answer["script"].(string)
			if question := word(answer["question"]); question != "" {
				text = question + "\n"
			}
			if text == "" {
				return fmt.Errorf("That trigger has no condition.")
			}
			_, err = io.WriteString(cmd.OutOrStdout(), text)
			return err
		},
	}
}

// conditionKind is a condition by its kind, with what an AI runs on where that
// is not what the task runs on.
func conditionKind(kind, model, effort string) string {
	kind = assistant.ConditionName(kind)
	if model != "" {
		kind += " on " + model
	}
	if effort != "" {
		kind += " at " + effort + " effort"
	}
	return kind
}

// conditionLine is a trigger's condition by its kind, with what it last
// answered and when, empty for a trigger without one.
func conditionLine(row map[string]any) string {
	condition, _ := row["condition"].(map[string]any)
	line := word(condition["kind"])
	if line == "" || line == assistant.ConditionNone {
		return ""
	}
	line = conditionKind(line, word(condition["model"]), word(condition["effort"]))
	if says := word(condition["says"]); says != "" {
		line += ", " + stamp(condition["at"]).Local().Format("2006-01-02 15:04") + ": " + plaintext.Visible(foldLine(says))
	} else {
		line += ", not run yet"
	}
	if running, _ := condition["running"].(bool); running {
		line += ", running now"
	}
	return line
}
