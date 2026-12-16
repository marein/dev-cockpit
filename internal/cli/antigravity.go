package cli

import (
	"errors"
	"io"

	coderantigravity "github.com/marein/dev-cockpit/internal/coder/antigravity"
	"github.com/marein/dev-cockpit/internal/config"
	"github.com/marein/dev-cockpit/internal/filesystem"
	"github.com/marein/dev-cockpit/internal/notify"
	"github.com/spf13/cobra"
)

// antigravityStatusLimit bounds what one run of the status line reads: agy's
// state is a few kilobytes.
const antigravityStatusLimit = 1 << 20

// newAntigravityCommand groups what the cockpit's agy sessions run of it.
// Hidden like the claude group: it is not a user interface. Its names and
// flags stand in the --settings of every running agy session, so they never
// change.
func newAntigravityCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:    "antigravity",
		Short:  "Helpers the cockpit's agy sessions run",
		Hidden: true,
		Args:   cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			_ = cmd.Help()
			return errors.New("command required")
		},
	}
	cmd.AddCommand(newAntigravityStatusLineCommand())
	return cmd
}

// newAntigravityStatusLineCommand is the status line of every agy session the
// cockpit starts: agy's state as JSON on stdin, a change of the turn into the
// antigravity inbox, see coderantigravity.StatusLine. It prints nothing, so
// agy's own line stands alone, and it never fails and never writes to
// stderr: agy turns the line off for good after 30 failed runs in a row.
func newAntigravityStatusLineCommand() *cobra.Command {
	stateDir := config.DefaultStateDir
	var terminal, life string
	cmd := &cobra.Command{
		Use:   "status-line",
		Short: "Read agy's status JSON on stdin into the cockpit's inbox",
		Args:  cobra.NoArgs,
		Run: func(cmd *cobra.Command, args []string) {
			status, _ := io.ReadAll(io.LimitReader(cmd.InOrStdin(), antigravityStatusLimit))
			dir, err := filesystem.ExpandHome(stateDir)
			if err != nil {
				return
			}
			signal, ok := coderantigravity.NewStatusLine(dir).Signal(status, terminal, life)
			if !ok {
				return
			}
			_ = notify.WriteInbox(notify.InboxDir(dir, "antigravity"), signal.Terminal, signal.Event)
		},
	}
	cmd.Flags().StringVar(&stateDir, "state-dir", stateDir, "the state directory of the cockpit that started the session")
	cmd.Flags().StringVar(&terminal, "terminal", "", "the key the session was started under")
	cmd.Flags().StringVar(&life, "life", "", "the life of the session the words are kept for")
	return cmd
}
