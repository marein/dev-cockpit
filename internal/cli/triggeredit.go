package cli

import (
	"fmt"
	"io"
	"maps"
	"net/url"
	"strings"

	"github.com/marein/dev-cockpit/internal/localapi"
	"github.com/spf13/cobra"
)

func newTriggerEditCommand(opts *inspectOptions) *cobra.Command {
	var a triggerArgs
	cmd := &cobra.Command{
		Use:   "trigger-edit <id>",
		Short: "Change a standing trigger instead of making it again",
		Long: "Change one trigger by the id `trigger-list` shows, with the flags " +
			"`trigger-new` takes: only the flags you name change anything, everything else " +
			"stands. What can be " +
			"changed is the name with `--name` (an empty one takes the name away and the row reads by " +
			"the event again), the model with `--model` (`--model default` clears it back to " +
			"the assistant default, evaluated when it fires: your Triggers pick at the ring, else " +
			"Same as chat, a global one always names a model, `cli` is the CLI's own default), the effort with `--effort` the same way, the project of a pipeline or review " +
			"event with `--project` and its branch with `--branch` (an empty one takes it back to " +
			"whichever is checked out) and everything else the flags below name. Moving " +
			"the schedule or its zone works the next tick out again and the answer names it; " +
			"neither moves the stored zone, `timezone-set` is what does. What cannot is the event: " +
			"another event is another trigger, so make one and remove this. A trigger " +
			"that is done or expired is spent and is refused. Changing a terminal is a replacement, " +
			"`--terminal` names the whole list; one that stays keeps what it reached, so a barrier " +
			"waits on for the targets that have not arrived and counts a new one as not arrived " +
			"unless its job is already closed, and a removed one takes its state with it. What the " +
			"trigger already did is untouched: how often it fired, when it was made, the " +
			"events waiting in its window, and a reaction that runs right now, which keeps the task " +
			"it was given. You can change your own and the global ones. Only a global one takes `--coder`, another coder needs `--model` with it. " +
			"Only a global one takes `--file`: it adds a file to its `trigger-files` or replaces the one of the same name, the others stay. " +
			"`--condition-script` or `--condition-ai` sets or replaces its condition, `--condition none` removes it, `trigger-new --help` says how one works. " +
			"`--condition-model` and `--condition-effort` alone change what its AI runs on, another coder clears both. The answer names what changed.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			var err error
			if a.conditionForm, err = conditionFields(cmd.InOrStdin(), a, cmd.Flags().Changed); err != nil {
				return err
			}
			return runTriggerEdit(cmd.OutOrStdout(), *opts, args[0], a, cmd.Flags().Changed)
		},
	}
	triggerFlags(cmd, &a)
	return cmd
}

// runTriggerEdit posts what was named and nothing else: a field the form does
// not carry is one nobody named, and the server leaves that one standing. That
// is the same reading a create gets, so there is one rule and one handler for
// both.
func runTriggerEdit(out io.Writer, opts inspectOptions, id string, a triggerArgs, named func(string) bool) error {
	form := url.Values{"form": {"edit"}, "id": {strings.TrimSpace(id)}}
	if named("name") {
		// An empty --name clears the name, the way the page's emptied field
		// does: the field is there and says none, rather than not being there.
		form.Set("name", strings.TrimSpace(a.name))
	}
	if named("task") {
		form.Set("task", strings.TrimSpace(a.task))
	}
	if named("coder") {
		form.Set("coder", modelField(a.coder))
	}
	if named("model") {
		// `default` posts the empty field, which clears the trigger's own model
		// the way the page's select does with its first entry.
		form.Set("model", modelField(a.model))
	}
	if named("effort") {
		form.Set("effort", modelField(a.effort))
	}
	if named("cron") {
		form.Set("spec", strings.TrimSpace(a.spec))
	}
	if named("tz") {
		form.Set("timezone", strings.TrimSpace(a.zone))
	}
	if named("project") {
		form.Set("project", strings.TrimSpace(a.project))
	}
	if named("branch") {
		form.Set("branch", strings.TrimSpace(a.branch))
	}
	if named("until") {
		form.Set("until", strings.TrimSpace(a.until))
	}
	if named("batch") {
		form.Set("batch", strings.TrimSpace(a.batch))
	}
	if named("once") {
		// The empty value is what the page's box posts when it is unchecked: the
		// field is there and says no, rather than not being there at all.
		form.Set("once", "")
		if a.once {
			form.Set("once", "on")
		}
	}
	if named("all") {
		form.Set("mode", "any")
		if a.all {
			form.Set("mode", "all")
		}
	}
	if named("terminal") {
		form["terminal"] = []string{""}
		for _, terminal := range a.terminals {
			if terminal = strings.TrimSpace(terminal); terminal != "" {
				form.Add("terminal", terminal)
			}
		}
	}
	maps.Copy(form, a.conditionForm)
	if named("file") {
		files, err := absolutePaths(a.files)
		if err != nil {
			return err
		}
		form["file"] = files
	}
	// form holds the action and the id and nothing else: nothing was named, so
	// there is nothing to change and no call to make.
	if len(form) == 2 {
		return fmt.Errorf("Name what to change: --name, --task, --coder, --model, --effort, --terminal, --all, --project, --branch, --cron, --tz, --once, --until, --batch, --file, --condition-script, --condition-ai, --condition-model, --condition-effort or --condition none.")
	}
	client, err := localapi.Dial(opts.stateDir, opts.assistantID)
	if err != nil {
		return err
	}
	answer, err := client.PostForm(assistantTriggersPath, form, actionTimeout)
	if err != nil {
		return err
	}
	changed := word(answer["changed"])
	if changed == "" {
		changed = "nothing"
	}
	fmt.Fprintf(out, "%s changed: %s\n", word(answer["id"]), changed)
	io.WriteString(out, scheduleLine(answer))
	io.WriteString(out, ignoredLine(answer))
	return nil
}
