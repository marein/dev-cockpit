package cli

import (
	"fmt"
	"io"
	"net/url"
	"strings"

	"github.com/marein/dev-cockpit/internal/localapi"
	"github.com/spf13/cobra"
)

func newTriggerPauseCommand(opts *inspectOptions) *cobra.Command {
	return &cobra.Command{
		Use:   "trigger-pause <id>",
		Short: "Pause a trigger until it is resumed",
		Long: "Pause one trigger by the id `trigger-list` shows. A paused trigger starts neither its condition nor " +
			"its task. What happens during the pause is lost for good. Events that wait for the next " +
			"run are dropped. A run that has begun finishes and delivers its answer. A paused trigger still " +
			"expires, and `trigger-edit` still changes it. `trigger-resume` ends the pause. You can pause your own " +
			"and the global ones. A trigger that is done or expired is refused.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runTriggerPause(cmd.OutOrStdout(), *opts, args[0], true)
		},
	}
}

func newTriggerResumeCommand(opts *inspectOptions) *cobra.Command {
	return &cobra.Command{
		Use:   "trigger-resume <id>",
		Short: "Resume a paused trigger",
		Long: "Resume one paused trigger by the id `trigger-list` shows. It reacts to what happens from now on. What " +
			"happened during the pause stays lost. A pipeline, a review comment or a coder signal from just before " +
			"the resume may still arrive. A schedule goes on with its next tick, which the answer names. You can " +
			"resume your own and the global ones.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runTriggerPause(cmd.OutOrStdout(), *opts, args[0], false)
		},
	}
}

func runTriggerPause(out io.Writer, opts inspectOptions, id string, pause bool) error {
	client, err := localapi.Dial(opts.stateDir, opts.assistantID)
	if err != nil {
		return err
	}
	action, done, already := "resume", "resumed", "is not paused"
	if pause {
		action, done, already = "pause", "paused", "is already paused"
	}
	answer, err := client.PostForm(assistantTriggersPath, url.Values{
		"form": {action},
		"id":   {strings.TrimSpace(id)},
	}, actionTimeout)
	if err != nil {
		return err
	}
	if changed, _ := answer["changed"].(bool); !changed {
		fmt.Fprintf(out, "%s %s, nothing changed\n", word(answer["id"]), already)
		return nil
	}
	fmt.Fprintf(out, "%s is %s\n", word(answer["id"]), done)
	io.WriteString(out, scheduleLine(answer))
	return nil
}
