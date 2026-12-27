package cli

import (
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/marein/dev-cockpit/internal/localapi"
	"github.com/marein/dev-cockpit/internal/web"
	"github.com/spf13/cobra"
)

func newTriggerShowCommand(opts *inspectOptions) *cobra.Command {
	entries := 0
	full := false
	contains := ""
	cmd := &cobra.Command{
		Use:   "trigger-show <id>",
		Short: "Show the answers of one global trigger",
		Long: "Show one global trigger as `trigger-list` does, the folder for its files and its " +
			"history, newest last: its answers and the notes about its approvals and compose runs, " +
			"each with its time and what it is about. A failed " +
			"answer carries its error, one that still runs is named at the end. The id is from " +
			"`trigger-list --global`. The reading is capped by default and says so: `--entries` shows more, " +
			"`--full` lifts the cut of each text, `--contains` keeps the entries carrying a word and searches " +
			"past the cap. " +
			"Changes no trigger. Makes a missing folder for files. An unread answer stays unread.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runTriggerShow(cmd.OutOrStdout(), *opts, args[0], contains, entries, full)
		},
	}
	cmd.Flags().IntVar(&entries, "entries", 0, "how many entries to show (default the recent ones)")
	cmd.Flags().BoolVar(&full, "full", false, "show the task and the entries whole, without the cut")
	cmd.Flags().StringVar(&contains, "contains", "", "show only the entries carrying this word")
	return cmd
}

func runTriggerShow(out io.Writer, opts inspectOptions, id, contains string, entries int, full bool) error {
	if strings.TrimSpace(id) == "" {
		return errors.New("Name a trigger, trigger-list --global lists the global ones.")
	}
	client, err := localapi.Dial(opts.stateDir, opts.assistantID)
	if err != nil {
		return err
	}
	contains = strings.TrimSpace(contains)
	answer, err := client.GetJSON(transcriptPath(web.GlobalTriggersPath, id, contains, entries, full), assistantReadTimeout)
	if err != nil {
		return err
	}
	_, err = io.WriteString(out, formatTriggerHistory(contains, full, answer))
	return err
}

func formatTriggerHistory(contains string, full bool, answer map[string]any) string {
	row, _ := answer["trigger"].(map[string]any)
	raw, _ := answer["messages"].([]any)
	dropped, total := count(answer["dropped"]), count(answer["messageCount"])

	var b strings.Builder
	printTrigger(&b, row, triggerReport{Filter: triggerFilter{Full: full}})
	if files := word(answer["files"]); files != "" {
		fmt.Fprintf(&b, "  files     %s\n", files)
	}
	b.WriteString("\n")
	if open, _ := row["open"].(bool); !open {
		b.WriteString("This trigger is spent, it fires no more.\n")
	}
	switch {
	case total == 0:
		b.WriteString("This trigger has no answers.\n")
	case contains != "":
		fmt.Fprintf(&b, "%d of %d entries contain %s.\n", len(raw)+dropped, total, quoted(contains))
	case total == 1:
		b.WriteString("1 entry.\n")
	default:
		fmt.Fprintf(&b, "%d entries.\n", total)
	}
	writeDropped(&b, contains, len(raw), dropped)
	for _, entry := range raw {
		m, _ := entry.(map[string]any)
		header := "answer"
		if note, _ := m["note"].(bool); note {
			header = "note"
		}
		header += " " + jsonTime(m["createdAt"])
		text := word(m["content"])
		if state := word(m["state"]); state != "" && state != "complete" {
			header += ", " + state
		}
		if reason := word(m["error"]); reason != "" {
			text = strings.TrimSpace(text + "\n\nError: " + reason)
		}
		writeMessage(&b, header, word(m["headline"]), text)
	}
	if since := jsonTime(answer["reactingSince"]); since != "" {
		writeMessage(&b, "running since "+since, word(answer["reactingFor"]), "Still running, there is no answer yet.")
	}
	return b.String()
}
