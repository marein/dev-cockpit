package cli

import (
	"fmt"
	"io"
	"net/url"
	"strings"

	"github.com/marein/dev-cockpit/internal/localapi"
	"github.com/spf13/cobra"
)

func newTriggerDeleteCommand(opts *inspectOptions) *cobra.Command {
	return &cobra.Command{
		Use:   "trigger-delete <id>",
		Short: "Remove a trigger",
		Long: "Remove one trigger by the id `trigger-list` shows. You can remove your own and the global " +
			"ones, never another assistant's. A global one takes its history and its files along, and its " +
			"running reaction ends. To change one " +
			"instead of taking it away, `trigger-edit`.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runTriggerDelete(cmd.OutOrStdout(), *opts, args[0])
		},
	}
}

func runTriggerDelete(out io.Writer, opts inspectOptions, id string) error {
	client, err := localapi.Dial(opts.stateDir, opts.assistantID)
	if err != nil {
		return err
	}
	if _, err := client.PostForm(assistantTriggersPath, url.Values{
		"form": {"remove"},
		"id":   {strings.TrimSpace(id)},
	}, actionTimeout); err != nil {
		return err
	}
	fmt.Fprintf(out, "%s is removed\n", strings.TrimSpace(id))
	return nil
}
