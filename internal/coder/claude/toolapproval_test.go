package claude

import (
	"path/filepath"
	"slices"
	"testing"

	"github.com/marein/dev-cockpit/internal/assistant"
)

// relay is the relay the cockpit hands a turn, see assistant.Workspace.
var relay = []string{"/opt/dc/dev-cockpit", "tool-approval-relay", "--as", "abc"}

// A turn of a claude that can ask runs behind the relay the cockpit handed
// it, which hands it the prompt: claude asks its permission prompts over stdio
// and carries no prompt in its argv. The Ollama route runs behind it the same
// way.
func TestATurnAsksItsToolApprovalsThroughTheRelay(t *testing.T) {
	withOllamaOnPath(t)
	r := &runner{sessions: stubSessions{}, launched: newOllamaSessions(t.TempDir()), asksTools: true}
	workdir := filepath.Join(t.TempDir(), "instances", "abc", "workspace")
	for _, req := range []assistant.TurnRequest{
		{SessionID: sessionID, Workdir: workdir, Prompt: "--hello", Relay: relay},
		{SessionID: sessionID, Workdir: workdir, Prompt: "--hello", Model: "ollama/qwen3.5:cloud", Relay: relay},
	} {
		cmd, err := r.Command(req)
		if err != nil {
			t.Fatal(err)
		}
		if cmd.Name != relay[0] || len(cmd.Args) < 6 || !slices.Equal(cmd.Args[:5], append(slices.Clone(relay[1:]), "--", "--hello")) {
			t.Fatalf("want the relay with the prompt behind its separator, got %s %q", cmd.Name, cmd.Args)
		}
		coder := cmd.Args[5:]
		want := "claude"
		if req.Model != "" {
			want = "ollama"
		}
		if coder[0] != want {
			t.Fatalf("want %s behind the relay, got %q", want, coder)
		}
		if !hasPair(coder, "--input-format", "stream-json") || !hasPair(coder, "--permission-prompt-tool", "stdio") {
			t.Fatalf("want stdio prompts and stream input, got %q", coder)
		}
		if slices.Contains(coder, "--hello") || slices.Contains(coder, "--mcp-config") {
			t.Fatalf("want no prompt and no MCP approval server in claude's argv, got %q", coder)
		}
	}
}

func hasPair(args []string, flag, value string) bool {
	i := slices.Index(args, flag)
	return i >= 0 && i+1 < len(args) && args[i+1] == value
}

// A compaction is a turn like any other: its /compact goes through the relay.
func TestACompactionAsksThroughTheRelayToo(t *testing.T) {
	r := &runner{sessions: stubSessions{}, launched: newOllamaSessions(t.TempDir()), asksTools: true}
	cmd, err := r.CompactCommand(assistant.TurnRequest{SessionID: sessionID, Resume: true, Workdir: "/work", Prompt: "ignored", Relay: relay})
	if err != nil {
		t.Fatal(err)
	}
	if cmd.Name != relay[0] || !slices.Equal(cmd.Args[3:5], []string{"--", "/compact"}) {
		t.Fatalf("want /compact handed over by the relay, got %q", cmd.Args)
	}
}

// A claude without the flags, or a turn the cockpit handed no relay, runs the
// way it always did, the prompt last behind the end of options.
func TestATurnOfAClaudeThatCannotAskAsksNothing(t *testing.T) {
	for _, r := range []*runner{
		{sessions: stubSessions{}, launched: newOllamaSessions(t.TempDir())},
		{sessions: stubSessions{}, launched: newOllamaSessions(t.TempDir()), asksTools: true},
	} {
		req := assistant.TurnRequest{SessionID: sessionID, Workdir: "/work", Prompt: "hello"}
		if !r.asksTools {
			req.Relay = relay
		}
		cmd, err := r.Command(req)
		if err != nil {
			t.Fatal(err)
		}
		if cmd.Name != "claude" || slices.Contains(cmd.Args, "--permission-prompt-tool") || !slices.Equal(cmd.Args[len(cmd.Args)-2:], []string{endOfOptions, "hello"}) {
			t.Fatalf("want claude with the prompt last and no tool approval, got %s %q", cmd.Name, cmd.Args)
		}
	}
}

// The flags are read off the help text as substrings: the prompt tool stands
// there only inside the text of --permission-prompts.
func TestTheToolApprovalFlagsAreReadOffTheHelp(t *testing.T) {
	help := `  --input-format <format>  Input format (only works with --print)
  --permission-prompts <target>  Who answers permission prompts with --print: "host" (the SDK host or
                                 --permission-prompt-tool) or "none"`
	if missing := missingFlags(help, toolApprovalFlags); len(missing) != 0 {
		t.Fatalf("want every flag found, missing %q", missing)
	}
	if missing := missingFlags("  --mcp-config <configs...>", toolApprovalFlags); !slices.Equal(missing, []string{"--input-format", "--permission-prompt-tool"}) {
		t.Fatalf("want the two missing flags named, got %q", missing)
	}
}
