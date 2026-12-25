package cli

import (
	"fmt"
	"io"
	"net/url"
	"strings"

	"github.com/marein/dev-cockpit/internal/assistant"
	"github.com/marein/dev-cockpit/internal/localapi"
	"github.com/spf13/cobra"
)

// newTimezoneGetCommand answers where the user sits, in one line. The same
// two facts ride in every `trigger-list`, but a caller that only wants to know
// which clock a schedule would be read on would have to buy the whole list to
// read them, and "which time zone am I in" is a question the user asks on its
// own.
func newTimezoneGetCommand(opts *inspectOptions) *cobra.Command {
	return &cobra.Command{
		Use:   "timezone-get",
		Short: "Say which zone new schedules are read in",
		Long: "Say the zone a schedule takes when it names none of its own, whether anybody stored " +
			"it and which zone this server runs in. Nobody has stored one until `timezone-set` is " +
			"run, and until then a schedule is read on this server's clock, which is nobody's " +
			"answer about where they are. Reads only, changes nothing.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runTimezoneGet(cmd.OutOrStdout(), *opts)
		},
	}
}

func runTimezoneGet(out io.Writer, opts inspectOptions) error {
	client, err := localapi.Dial(opts.stateDir, opts.assistantID)
	if err != nil {
		return err
	}
	answer, err := client.GetJSON(assistantTriggersPath+"?timezone=1", inputTimeout)
	if err != nil {
		return err
	}
	_, err = io.WriteString(out, timezoneLine(answer))
	return err
}

// timezoneLine is that one line. A stored zone and this server's own are two
// different facts and the sentence says which it is looking at: a stored one
// is where the user said they are, an unstored one is only the host's setting
// and says nothing about anybody.
func timezoneLine(answer map[string]any) string {
	server := word(answer["server"])
	if stored, _ := answer["stored"].(bool); stored {
		return fmt.Sprintf("New schedules are read in %s, the stored zone; this server runs in %s.\n",
			word(answer["timezone"]), server)
	}
	return fmt.Sprintf("Nobody stored a zone, so new schedules are read in %s, this server's own; timezone-set stores one.\n", server)
}

// newTimezoneSetCommand stores the zone new schedules are read in. It is a
// verb of its own and not a flag on a trigger, and that line is the whole
// point: `--tz` says where one schedule's clock hangs, this says where the
// user sits. In the browser a person picks the zone and sees the field they
// picked it in; here a turn picks one out of a sentence on their behalf, and a
// choice somebody derived must never become the default every later schedule
// starts on. Making that its own command draws the line in the tool instead of
// leaving it to a rule somebody has to remember.
func newTimezoneSetCommand(opts *inspectOptions) *cobra.Command {
	return &cobra.Command{
		Use:   "timezone-set <zone>",
		Short: "Store the zone new schedules are read in",
		Long: "Store the zone a schedule takes when it names none of its own, an IANA name like " +
			"Europe/Berlin, never an offset. Use it only when the user says where they are, \"I am in " +
			"Berlin\", and never to record a zone you worked out from something they wrote. For " +
			"one schedule in another place, \"nine o'clock in New York\", pass `--tz` to " +
			"`trigger-new` instead: that is a zone for that schedule and it moves nothing here. " +
			"What already stands is untouched either way, every schedule carries the zone it was " +
			"made with. `timezone-get` says which zone is in force and whether it is stored.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runTimezoneSet(cmd.OutOrStdout(), *opts, args[0])
		},
	}
}

func runTimezoneSet(out io.Writer, opts inspectOptions, zone string) error {
	zone = strings.TrimSpace(zone)
	if _, err := assistant.LoadZone(zone); err != nil {
		return err
	}
	client, err := localapi.Dial(opts.stateDir, opts.assistantID)
	if err != nil {
		return err
	}
	answer, err := client.PostForm(assistantTriggersPath, url.Values{
		"form":     {"timezone"},
		"timezone": {zone},
	}, actionTimeout)
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "new schedules are read in %s\n", word(answer["timezone"]))
	return nil
}
