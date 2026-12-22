package coder

import (
	"strconv"
	"time"
)

// Running is one live tmux session backed by a recognised coder process.
type Running struct {
	Identifier   string // stable session ID used in URLs/UI
	TmuxSession  string // underlying tmux session name
	PID          string
	Name         string
	StartedAt    time.Time
	CWD          string
	TabPos       int      // tab strip position from @dc_tab_pos, 0 when unset
	TabGroup     string   // split view group id from @dc_tab_group, empty when ungrouped
	TabGroupPos  int      // position inside the group from @dc_tab_gpos, 0 when unset
	TabGroupName string   // group display name from @dc_tab_gname, may be empty
	TabGroupCol  int      // column inside the group from @dc_tab_gcol, 0 for a column of its own
	Carried      []string // session ids the pane was listed under, oldest first, from @dc_coder_ids
}

// Launch names the coder's terminal from its start to its end, whatever session
// the coder runs in it. No two terminals share one. A page that shows the
// terminal holds it, see Addressed.
func (r Running) Launch() string { return launchOf(r.TmuxSession, r.StartedAt) }

func launchOf(pane string, started time.Time) string {
	var at int64
	if !started.IsZero() {
		at = started.UnixMilli()
	}
	return pane + "-" + strconv.FormatInt(at, 10)
}

// StartOptions control how a new provider session is launched.
type StartOptions struct {
	AutomaticApproval bool
	// Task is the first prompt the session comes up with. It travels in the
	// CLI's argv, never typed into the pane, so it cannot be lost to a CLI that
	// has not read stdin yet.
	Task string
	// Model is the model the session starts on, the name the coder's CLI
	// takes behind its own flag. Empty leaves the choice to the CLI, its own
	// default. It is cleaned by the one rule every model name goes through,
	// assistant.CleanModel, and refused with that rule's sentence.
	Model string
	// Effort is the level the session starts at, one of the coder's own
	// (EffortsFor), empty for the CLI's own default.
	Effort string
}

// Snapshot captures the present state of every session category.
type Snapshot struct {
	Running   []Running
	Inactive  []Session
	Resumable []Session // every stored session, including those already running
}
