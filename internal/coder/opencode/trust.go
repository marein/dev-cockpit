package opencode

// opencode asks no workspace trust question. claude and copilot stop a fresh
// directory on a "do you trust this folder?" dialog and keep the answer in
// their config, which is why their runtimes implement coder.WorkdirTruster
// and write that answer ahead of a start. opencode's TUI starts straight into a
// project it has never seen (2.6.4), so there is nothing to write and the
// runtime leaves the capability out on purpose. What gates a session's tool use
// instead is opencode's permission configuration, and the one choice the
// cockpit makes about it is the --auto flag when a session is started with
// automatic approval, see runtime.go.
