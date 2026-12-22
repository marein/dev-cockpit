package cli

import (
	"errors"
	"fmt"
	"io"
	"net/url"
	"path/filepath"
	"strings"
	"time"

	"github.com/marein/dev-cockpit/internal/assistant"
	"github.com/marein/dev-cockpit/internal/filesystem"
	"github.com/marein/dev-cockpit/internal/localapi"
	"github.com/marein/dev-cockpit/internal/plaintext"
	"github.com/spf13/cobra"
)

// The inspection commands read state files directly. Acting cannot: a state
// directory belongs to one serve process, and writing tmux or a state file from
// the side would bypass its caches and its event stream. So this goes through
// the running server, over the socket in its state directory, and lands in
// exactly the handler a browser would hit.

// Typing into a terminal is one tmux call and answers immediately. Starting a
// coder or removing a project is a session coming up or terminals going down,
// which is seconds of work, so those get a bound that does not cut it off half
// way.
const (
	inputTimeout  = 10 * time.Second
	actionTimeout = 90 * time.Second
)

func newSendCommand(opts *inspectOptions) *cobra.Command {
	return &cobra.Command{
		Use:   "coder-send-prompt <terminal> <text>",
		Short: "Send a prompt to a running coder",
		Long: "Send text to a coder the cockpit runs, the way the prompt box does: " +
			"the text is typed into the session and submitted. The terminal is a coder id " +
			"from `status`.",
		Args: cobra.MinimumNArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runSend(cmd.OutOrStdout(), *opts, args[0], strings.Join(args[1:], " "))
		},
	}
}

func runSend(out io.Writer, opts inspectOptions, target, text string) error {
	if strings.TrimSpace(text) == "" {
		return errors.New("nothing to send")
	}
	return postInput(out, opts, target, []map[string]string{{"prompt": text}}, "sent to "+target)
}

func newKeysCommand(opts *inspectOptions) *cobra.Command {
	return &cobra.Command{
		Use:   "coder-send-control-keys <terminal> <key> [<key>...]",
		Short: "Press keys in a running coder",
		Long: "Press named keys in a coder the cockpit runs, in the order given. This is how a " +
			"dialog is answered: a chooser takes keys, and text sent to it lands in the chooser as " +
			"text instead of choosing anything. Known keys are arrow-up, arrow-down, arrow-left, " +
			"arrow-right, enter, escape, tab, space, backspace, page-up and page-down, and ctrl-, " +
			"alt- and meta- in front of them. Read the screen with `terminal-screen` first: " +
			"the marked option is where the cursor stands, and the keys count from there.",
		Args: cobra.MinimumNArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runKeys(cmd.OutOrStdout(), *opts, args[0], args[1:])
		},
	}
}

func runKeys(out io.Writer, opts inspectOptions, target string, keys []string) error {
	items := make([]map[string]string, 0, len(keys))
	for _, key := range keys {
		if key = strings.TrimSpace(key); key != "" {
			items = append(items, map[string]string{"control": key})
		}
	}
	if len(items) == 0 {
		return errors.New("nothing to press")
	}
	// One request for the whole sequence, so the keys arrive in this order and
	// nothing of the person's own typing can land between two of them.
	return postInput(out, opts, target, items, fmt.Sprintf("pressed %s in %s", strings.Join(keys, " "), target))
}

// postInput sends one batch of input the way the prompt box does.
func postInput(out io.Writer, opts inspectOptions, target string, items []map[string]string, done string) error {
	client, err := localapi.Dial(opts.stateDir, opts.assistantID)
	if err != nil {
		return err
	}
	if _, err := client.PostJSON("/coders/"+target+"/input", map[string]any{"items": items}, inputTimeout); err != nil {
		return err
	}
	fmt.Fprintln(out, done)
	return nil
}

func newResumeCoderCommand(opts *inspectOptions) *cobra.Command {
	return &cobra.Command{
		Use:   "coder-resume <terminal>",
		Short: "Bring a stopped coder session back",
		Long: "Resume a coder session that is not running any more. `status` lists " +
			"those as resumable: their transcript is still there, only the terminal is gone. " +
			"The session comes back with its history, and this prints the identifier `coder-send-prompt` " +
			"takes, which is what a follow up needs. A session that is already running is " +
			"answered with its own identifier, so calling this twice costs nothing.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runResumeCoder(cmd.OutOrStdout(), *opts, args[0])
		},
	}
}

func runResumeCoder(out io.Writer, opts inspectOptions, target string) error {
	resumed, err := postCoderAction(opts, target, "resume")
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "coder %s resumed in %s\n", text(resumed["id"]), text(resumed["project"]))
	return nil
}

func newStopCoderCommand(opts *inspectOptions) *cobra.Command {
	return &cobra.Command{
		Use:   "coder-stop <terminal>",
		Short: "Stop a running coder session, keeping it resumable",
		Long: "Stop a coder session the way the stop button does: the terminal goes away, the " +
			"session and its transcript stay, and `coder-resume` brings it back under the same " +
			"identifier. A job steering this coder ends with it, because a stopped " +
			"coder cannot report again, while a trigger on this terminal stands: the " +
			"session keeps its identifier.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runStopCoder(cmd.OutOrStdout(), *opts, args[0])
		},
	}
}

func runStopCoder(out io.Writer, opts inspectOptions, target string) error {
	stopped, err := postCoderAction(opts, target, "stop")
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "coder %s stopped, it can be resumed\n", text(stopped["name"]))
	return nil
}

// keepRetiredYes keeps the --yes flag the delete commands took before the
// user's approval became the confirmation. It is parsed and ignored, so a call
// written for the old commands still runs, and hidden, so no help offers it.
// TODO(v2.0.0): drop the --yes flag entirely.
func keepRetiredYes(cmd *cobra.Command) *cobra.Command {
	flags := cmd.Flags()
	var ignored bool
	flags.BoolVar(&ignored, "yes", false, "ignored, the user's approval replaced it")
	_ = flags.MarkDeprecated("yes", "the user's approval replaced it")
	return cmd
}

func newDeleteCoderCommand(opts *inspectOptions) *cobra.Command {
	return keepRetiredYes(&cobra.Command{
		Use:   "coder-delete <terminal>...",
		Short: "Delete coder sessions for good, once the user approves",
		Long: "Delete a coder session: it is stopped if it runs, and its session is removed " +
			"from the coder. There is no way back, the transcript is gone and `coder-resume` cannot " +
			"bring it up again. Use `coder-stop` when the work may still be needed. Nothing can " +
			"ever come from that terminal again, so an open job of it is closed with that reason, " +
			"a trigger waiting for the terminal fires once for the deletion, and one that had no " +
			"other terminal left is removed; the outcome says how many went. The delete asks the " +
			"user first: the answer says `waits for the user's approval` at once and never waits " +
			"for the decision, and the coder is deleted when they approve. When they deny it, let " +
			"half an hour pass or the cockpit restarts while it waits, the coder stays. Either way " +
			"a note lands in your thread with the outcome; do not wait, sleep or poll for it, and " +
			"do not run the delete again while it waits, a second one is refused. The user can " +
			"turn the question off for every assistant, when approving or with the Coder delete " +
			"approval under Settings › Assistants › Approvals; you cannot. With the question off " +
			"the delete runs at once and prints what it deleted." + deleteManyHelp("coders"),
		Args: cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) > 1 {
				return runDeleteMany(cmd.OutOrStdout(), *opts, "/coders/delete", "terminal", args)
			}
			return runDeleteCoder(cmd.OutOrStdout(), *opts, args[0])
		},
	})
}

func runDeleteCoder(out io.Writer, opts inspectOptions, target string) error {
	deleted, err := postCoderAction(opts, target, "delete")
	if err != nil {
		return err
	}
	if jsonBool(deleted["pending"]) {
		_, err = io.WriteString(out, approvalLine(deleted))
		return err
	}
	line := "coder " + text(deleted["name"]) + " deleted"
	// What the deletion took with it, in the server's own words: the page's
	// flash and the toast say the same sentence, there is one source for it.
	// The answer carries the field only when something went, so it is read
	// raw: text() spells an absent value as a question mark, which is right
	// for a name and turned every plain deletion into "deleted, ?".
	if dropped, _ := deleted["dropped"].(string); dropped != "" {
		line += ", " + dropped
	}
	fmt.Fprintln(out, line)
	return nil
}

// postCoderAction posts one of the coder routes that take no body, which is
// what resuming, stopping and deleting a session are.
func postCoderAction(opts inspectOptions, target, action string) (map[string]any, error) {
	client, err := localapi.Dial(opts.stateDir, opts.assistantID)
	if err != nil {
		return nil, err
	}
	return client.PostForm("/coders/"+strings.TrimSpace(target)+"/"+action, url.Values{}, actionTimeout)
}

func newCoderCommand(opts *inspectOptions) *cobra.Command {
	var coderID, agent, prompt, doneWhen, then string
	var pick assistant.ModelPick
	cmd := &cobra.Command{
		Use:   "coder-new <project> [name]",
		Short: "Start a coder in a project",
		Long: "Start a coder session the same way the new coder form does. The project is " +
			"a name from `status` or an absolute path, the name is what the " +
			"session is called and may be left out, it is then named after its first prompt. " +
			"Prints the identifier, which is what `coder-send-prompt` takes.\n\n" +
			"--then is the sequel: what happens once this job closes done. It is wired in this " +
			"call, so nothing can finish before the arrangement stands, and it fires once. The " +
			"sequel runs in a session of its own, so its task has to be self contained: the " +
			"project, what to start, where the report goes. It needs --done-when, a sequel " +
			"hangs on a steered job, and it expires with that job: when the job is over, so " +
			"is the sequel. A sequel that starts a coder passes it its own --done-when, and its " +
			"own --then for a further stage: without --done-when that coder runs unsteered, " +
			"without --then the chain ends there.",
		Args: cobra.RangeArgs(1, 2),
		RunE: func(cmd *cobra.Command, args []string) error {
			name := ""
			if len(args) > 1 {
				name = args[1]
			}
			return runNewCoder(cmd.OutOrStdout(), *opts, args[0], name, coderID, agent, pick, prompt, doneWhen, then)
		},
	}
	cmd.Flags().StringVar(&coderID, "coder", "", "which coder answers (default: the cockpit's first installed one)")
	cmd.Flags().StringVar(&agent, "agent", "", agentUsage(knownCoders("", nil, nil)))
	cmd.Flags().StringVar(&pick.Model, "model", "", "model the session starts on (default: the coder's own default)")
	cmd.Flags().StringVar(&pick.Effort, "effort", "", "effort level the session starts at, claude, codex and opencode only, one model-list names (default: the coder's start effort, the CLI's with --model)")
	cmd.Flags().StringVar(&prompt, "prompt", "", "task the coder starts working on")
	cmd.Flags().StringVar(&doneWhen, "done-when", "", "steer the coder until this is true, then report")
	cmd.Flags().StringVar(&then, "then", "", "what to do once this job closes done, wired in this call, fires once")
	return cmd
}

// startedLine is the first line coder-new prints. The model stands on it only
// when the call passed one that made a difference, one the session would not
// have started on without the flag (the cockpit answers what it would have
// been as modelDefault), and then as the cockpit answered it, so a turn that
// names the model to the user names what runs and never what it asked for;
// without the flag, or with the flag naming the default anyway, the line
// stays as it was and nothing is said about models. The effort follows the
// same rule, see pickWord.
func startedLine(id, project string, pick assistant.ModelPick, prompt string, created map[string]any) string {
	line := fmt.Sprintf("coder %s started in %s", id, project)
	if on := pickWord(pick.Model, created, "model", "modelDefault"); on != "" {
		line += " on " + on
	}
	if at := pickWord(pick.Effort, created, "effort", "effortDefault"); at != "" {
		line += " at " + at + " effort"
	}
	if prompt != "" {
		line += ", working on the task"
	}
	return line + "\n"
}

func runNewCoder(out io.Writer, opts inspectOptions, project, name, coderID, agent string, pick assistant.ModelPick, prompt, doneWhen, then string) error {
	client, err := localapi.Dial(opts.stateDir, opts.assistantID)
	if err != nil {
		return err
	}
	form := url.Values{
		"name":               {strings.TrimSpace(name)},
		"project":            {projectPath(opts.projectsDir, project)},
		"automatic_approval": {"on"},
	}
	if coderID = strings.TrimSpace(coderID); coderID != "" {
		form.Set("coder", coderID)
	}
	if agent = strings.TrimSpace(agent); agent != "" {
		form.Set("agent", agent)
	}
	// The model and the effort ride the same fields the dialog posts; the
	// server checks them with the rules every pick goes through, before the
	// session exists. A resume never carries one, a resumed session keeps its
	// own.
	pick.Model, pick.Effort = strings.TrimSpace(pick.Model), strings.TrimSpace(pick.Effort)
	if pick.Model != "" {
		form.Set("model", pick.Model)
	}
	if pick.Effort != "" {
		form.Set("effort", pick.Effort)
	}
	// The task starts the session instead of being typed into it afterwards, so
	// there is no window in which it can be lost.
	if prompt = strings.TrimSpace(prompt); prompt != "" {
		form.Set("prompt", prompt)
	}
	// The criterion travels with the create request, one call for both: the
	// server checks it before the session exists, so a refused criterion never
	// leaves a running coder without its job, and repeating the command cannot
	// pile up sessions on the same task.
	if doneWhen = strings.TrimSpace(doneWhen); doneWhen != "" {
		form.Set("done_when", doneWhen)
	}
	// The sequel travels with the same request as the criterion it hangs on: a
	// job can close before a second call could make the trigger, and that race
	// is exactly what a handover must not have.
	if then = strings.TrimSpace(then); then != "" {
		form.Set("then", then)
	}
	created, err := client.PostForm("/coders/new", form, actionTimeout)
	if err != nil {
		return err
	}
	id, _ := created["id"].(string)
	if id == "" {
		return errors.New("The cockpit started the coder but did not name it.")
	}
	io.WriteString(out, startedLine(id, project, pick, prompt, created))
	if doneWhen == "" {
		return nil
	}
	// The coder is running either way; a job that could not be attached is a
	// failure of the command, and the output above already said what runs.
	if steerError, _ := created["steerError"].(string); steerError != "" {
		return errors.New(steerError)
	}
	fmt.Fprintf(out, "steering it, %v checks at most\n", created["maxWakes"])
	if notice, _ := created["notice"].(string); notice != "" {
		fmt.Fprintln(out, notice)
	}
	if then == "" {
		return nil
	}
	// The coder runs and the job stands; a sequel that could not be wired is
	// a failure of the command, and the output above says what is in place.
	if thenError, _ := created["thenError"].(string); thenError != "" {
		return errors.New(thenError)
	}
	fmt.Fprintf(out, "trigger %v fires once when that job is done\n", created["trigger"])
	return nil
}

func newSteerCommand(opts *inspectOptions) *cobra.Command {
	var doneWhen, task string
	cmd := &cobra.Command{
		Use:   "coder-steer <terminal>",
		Short: "Steer a coder until a job is done",
		Long: "Steer a running coder: when it reports something, you are woken to check where " +
			"the job stands, and the user hears once it is done or stuck. The job is yours, " +
			"its reports land in your own thread. A coder another assistant already steers is " +
			"refused, and the refusal names them. The criterion is required and has to be " +
			"checkable, because that is what decides done. Fifty checks and eight hours per job, " +
			"then it stops on its own.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runSteer(cmd.OutOrStdout(), *opts, args[0], task, doneWhen)
		},
	}
	cmd.Flags().StringVar(&doneWhen, "done-when", "", "what has to be true for the job to count as done")
	cmd.Flags().StringVar(&task, "task", "", "what the coder was asked to do")
	return cmd
}

func runSteer(out io.Writer, opts inspectOptions, terminal, task, doneWhen string) error {
	client, err := localapi.Dial(opts.stateDir, opts.assistantID)
	if err != nil {
		return err
	}
	steered, err := client.PostForm(assistantJobsPath, url.Values{
		"form":      {"steer"},
		"terminal":  {strings.TrimSpace(terminal)},
		"task":      {strings.TrimSpace(task)},
		"done_when": {strings.TrimSpace(doneWhen)},
	}, actionTimeout)
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "steering %s, %v checks at most\n", text(steered["name"]), steered["maxWakes"])
	if notice, _ := steered["notice"].(string); notice != "" {
		fmt.Fprintln(out, notice)
	}
	return nil
}

func newReleaseCommand(opts *inspectOptions) *cobra.Command {
	return &cobra.Command{
		Use:   "coder-release <terminal>",
		Short: "Release a steered coder",
		Long: "Call a steered job off. The coder keeps running, it just stops waking you. " +
			"Only your own jobs: a coder another assistant steers is theirs, and the refusal names them.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runRelease(cmd.OutOrStdout(), *opts, args[0])
		},
	}
}

func runRelease(out io.Writer, opts inspectOptions, terminal string) error {
	client, err := localapi.Dial(opts.stateDir, opts.assistantID)
	if err != nil {
		return err
	}
	if _, err := client.PostForm(assistantJobsPath, url.Values{
		"form":     {"release"},
		"terminal": {strings.TrimSpace(terminal)},
	}, actionTimeout); err != nil {
		return err
	}
	fmt.Fprintf(out, "%s is released\n", strings.TrimSpace(terminal))
	return nil
}

// assistantJobsPath is where the steered jobs live, the same path the page
// posts to. A job belongs to the assistant, not to one conversation, so this
// command carries no conversation of its own.
const assistantJobsPath = "/assistants/jobs"

// newDeleteAssistantCommand removes an assistant for good. Deleting is in this
// group because assistants see each other and the user may ask one of them to
// clean up.
func newDeleteAssistantCommand(opts *inspectOptions) *cobra.Command {
	return keepRetiredYes(&cobra.Command{
		Use:   "assistant-delete <id>...",
		Short: "Delete assistants for good, once the user approves",
		Long: "Delete an assistant: its thread, its uploads, its jobs and its triggers are gone, and the " +
			"coders it was steering are handed back to the user, named in the outcome. There " +
			"is no way back. The id is from `assistant-list`. The delete asks the user first: " +
			"the answer says `waits for the user's approval` at once and never waits for the " +
			"decision, and the assistant is deleted when they approve. When they deny it, let " +
			"half an hour pass or the cockpit restarts while it waits, the assistant stays. Either " +
			"way a note lands in your thread with the outcome, unless the assistant deleted is " +
			"you; do not wait, sleep or poll for it, and do not run the delete again while it " +
			"waits, a second one is refused. The user can turn the question off for every " +
			"assistant, when approving or with the Assistant delete approval under Settings › " +
			"Assistants › Approvals; you cannot. With the question off the delete runs at once." + deleteManyHelp("assistants"),
		Args: cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) > 1 {
				return runDeleteMany(cmd.OutOrStdout(), *opts, "/assistants/delete", "assistant", args)
			}
			return runDeleteAssistant(cmd.OutOrStdout(), *opts, args[0])
		},
	})
}

func runDeleteAssistant(out io.Writer, opts inspectOptions, id string) error {
	id = strings.TrimSpace(id)
	client, err := localapi.Dial(opts.stateDir, opts.assistantID)
	if err != nil {
		return err
	}
	answer, err := client.PostForm("/assistants/"+id, url.Values{"form": {"delete"}}, actionTimeout)
	if err != nil {
		return err
	}
	if jsonBool(answer["pending"]) {
		_, err = io.WriteString(out, approvalLine(answer))
		return err
	}
	fmt.Fprintf(out, "assistant %s deleted\n", id)
	if released, _ := answer["released"].(string); released != "" {
		fmt.Fprintln(out, released)
	}
	return nil
}

// newNewAssistantCommand starts another assistant. The help repeats the rule
// of the instructions, because a turn reads this right before it runs it; the
// rule is the instructions' alone, the server refuses no caller.
func newNewAssistantCommand(opts *inspectOptions) *cobra.Command {
	var coderID, name, message string
	cmd := &cobra.Command{
		Use:   "assistant-new",
		Short: "Start another assistant, only when the user asks for exactly that",
		Long: "Start an assistant the way the page's New does: a thread, a workspace, jobs and " +
			"triggers of its own, the memory every assistant shares, nothing of yours. The first " +
			"message is answered the way the user's own messages are, so it has to stand alone: " +
			"the new assistant reads nothing of your thread. Prints the new id and its name, " +
			"which is what the user finds it by. Run it only when the user asked for exactly that, " +
			"never on your own idea: a trigger or a sequel whose task the user asked for counts as " +
			"their word, a task you thought of yourself does not. One call starts one assistant.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runNewAssistant(cmd.OutOrStdout(), *opts, coderID, name, message)
		},
	}
	cmd.Flags().StringVar(&coderID, "coder", "", "which coder answers (default: the one New on the page offers)")
	cmd.Flags().StringVar(&name, "name", "", "what it is called (default: named after its first message)")
	cmd.Flags().StringVar(&message, "message", "", "its first message, answered as if the user had sent it")
	return cmd
}

func runNewAssistant(out io.Writer, opts inspectOptions, coderID, name, message string) error {
	client, err := localapi.Dial(opts.stateDir, opts.assistantID)
	if err != nil {
		return err
	}
	form := url.Values{"form": {"new"}}
	for field, value := range map[string]string{"coder": coderID, "name": name, "message": message} {
		if value = strings.TrimSpace(value); value != "" {
			form.Set(field, value)
		}
	}
	created, err := client.PostForm("/assistants/new", form, actionTimeout)
	if err != nil {
		return err
	}
	id, _ := created["id"].(string)
	if id == "" {
		return errors.New("The cockpit started the assistant but did not name it.")
	}
	line := fmt.Sprintf("assistant %s started, called %s", id, quoted(plaintext.Visible(text(created["name"]))))
	if jsonBool(created["answering"]) {
		line += ", answering its first message"
	}
	fmt.Fprintln(out, line)
	if failed, _ := created["messageError"].(string); failed != "" {
		return errors.New(failed)
	}
	return nil
}

func newRenameAssistantCommand(opts *inspectOptions) *cobra.Command {
	return &cobra.Command{
		Use:   "assistant-rename <id> <name>",
		Short: "Rename an assistant only at the user's request",
		Long: "Rename yourself or another assistant only when the user explicitly asks. " +
			"Find the id with `assistant-list`. Quote names with spaces. " +
			"The command prints the old and new names.",
		Args: cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			id := strings.TrimSpace(args[0])
			renamed, err := postAssistantAction(*opts, id, url.Values{"form": {"rename"}, "title": {args[1]}})
			if err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "renamed assistant %s from %s to %s\n", id,
				quoted(plaintext.Visible(text(renamed["oldTitle"]))), quoted(plaintext.Visible(text(renamed["title"]))))
			return nil
		},
	}
}

// newSendPromptAssistantCommand sends a prompt to an assistant that already
// runs. Like assistant-new, the help repeats the rule of the instructions,
// because a turn reads this right before it runs it; the server refuses no
// caller.
func newSendPromptAssistantCommand(opts *inspectOptions) *cobra.Command {
	return &cobra.Command{
		Use:   "assistant-send-prompt <id> <text>",
		Short: "Send a prompt to an assistant, only when the user asks for exactly that",
		Long: "Send text to an assistant that already runs, another one or yourself, the way the user " +
			"types into its composer: it is the user's own message there, nothing marks it as yours. " +
			"It is answered at once, or waits in that assistant's queue while it answers something " +
			"else, sent to yourself until this turn ends. That assistant reads nothing of your thread, " +
			"so the text has to stand alone. The id is from `assistant-list`. Prints which assistant " +
			"got it and whether it answers now or waits. Run it only when the user asked for exactly " +
			"that, never on your own idea: a trigger or a sequel whose task the user asked for counts " +
			"as their word, a task you thought of yourself does not.",
		Args: cobra.MinimumNArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runSendPromptAssistant(cmd.OutOrStdout(), *opts, args[0], strings.Join(args[1:], " "))
		},
	}
}

func runSendPromptAssistant(out io.Writer, opts inspectOptions, id, message string) error {
	id = strings.TrimSpace(id)
	sent, err := postAssistantAction(opts, id, url.Values{"form": {"message"}, "message": {message}})
	if err != nil {
		return err
	}
	line := fmt.Sprintf("prompt sent to assistant %s, called %s", id, quoted(plaintext.Visible(text(sent["title"]))))
	if jsonBool(sent["queued"]) {
		line += ", waiting in its queue"
	} else {
		line += ", answering it now"
	}
	fmt.Fprintln(out, line)
	return nil
}

func postAssistantAction(opts inspectOptions, id string, form url.Values) (map[string]any, error) {
	if !assistant.ValidID(id) {
		return nil, fmt.Errorf("Invalid assistant id %q. Run `assistant-list` to see valid ids.", id)
	}
	client, err := localapi.Dial(opts.stateDir, opts.assistantID)
	if err != nil {
		return nil, err
	}
	return client.PostForm("/assistants/"+id, form, actionTimeout)
}

func newProjectCommand(opts *inspectOptions) *cobra.Command {
	var tags []string
	cmd := &cobra.Command{
		Use:   "project-new <name>",
		Short: "Create a project directory",
		Long: "Create a project the same way the new project form does: a directory under " +
			"the cockpit's projects root, ready for coders and shells. `--tag` assigns tags " +
			"in the same call and may repeat: existing tags are reused case insensitively, " +
			"unknown tags are created with the next free color, and an invalid tag refuses " +
			"the call before any directory is made.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runNewProject(cmd.OutOrStdout(), *opts, args[0], tags)
		},
	}
	cmd.Flags().StringArrayVar(&tags, "tag", nil, "tag to assign to the new project, repeatable")
	return cmd
}

func runNewProject(out io.Writer, opts inspectOptions, name string, tags []string) error {
	client, err := localapi.Dial(opts.stateDir, opts.assistantID)
	if err != nil {
		return err
	}
	form := url.Values{"project_name": {strings.TrimSpace(name)}}
	for _, tag := range tags {
		form.Add("tag", tag)
	}
	created, err := client.PostForm("/projects", form, actionTimeout)
	if err != nil {
		return err
	}
	if assigned, _ := created["tags"].([]any); len(assigned) > 0 {
		fmt.Fprintf(out, "project %s created at %s, tagged %s\n", text(created["name"]), text(created["path"]), formatTagSummary(assigned))
		return nil
	}
	fmt.Fprintf(out, "project %s created at %s\n", text(created["name"]), text(created["path"]))
	return nil
}

func newDeleteProjectCommand(opts *inspectOptions) *cobra.Command {
	return keepRetiredYes(&cobra.Command{
		Use:   "project-delete <name>...",
		Short: "Delete projects and everything in them, once the user approves",
		Long: "Delete a project the same way the projects page does: its coders and shells " +
			"are stopped and the directory is removed with everything in it. A project that " +
			"is the main repository of linked worktree projects takes those with it, and the " +
			"outcome names them. There is no undo, so only run this when the user asked for " +
			"exactly this project. The delete asks the user first: the answer says `waits for " +
			"the user's approval` at once and never waits for the decision, the user sees the " +
			"question on every page and on their phone, and the project is deleted when they " +
			"approve. When they deny it, let half an hour pass or the cockpit restarts while it " +
			"waits, the project stays. Either way a note lands in your thread with the outcome, " +
			"for an approved delete once the project is gone, its containers brought down first, " +
			"or with the reason it is not; " +
			"do not wait, sleep or poll for it, and do not run the delete again while it waits, " +
			"a second one is refused. The user can turn the question off for every assistant, " +
			"when approving or with the Project delete approval under Settings › Assistants › " +
			"Approvals; you cannot. With the question off the delete runs at once and prints " +
			"what it deleted, or that it is being deleted where its containers go down first." + deleteManyHelp("projects"),
		Args: cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) > 1 {
				return runDeleteMany(cmd.OutOrStdout(), *opts, "/projects/delete", "project", args)
			}
			return runDeleteProject(cmd.OutOrStdout(), *opts, args[0])
		},
	})
}

func runDeleteProject(out io.Writer, opts inspectOptions, name string) error {
	client, err := localapi.Dial(opts.stateDir, opts.assistantID)
	if err != nil {
		return err
	}
	answer, err := client.PostForm("/projects/delete", url.Values{"project": {strings.TrimSpace(name)}}, actionTimeout)
	if err != nil {
		return err
	}
	if jsonBool(answer["pending"]) {
		_, err = io.WriteString(out, approvalLine(answer))
		return err
	}
	// A project that runs containers is deleted in the background: its compose
	// stacks are brought down first, and the cockpit answers before that is
	// through, so the word here says what is true at this moment.
	if jsonBool(answer["deleting"]) {
		fmt.Fprintf(out, "project %s is being deleted, its containers go down first\n", text(answer["name"]))
	} else {
		fmt.Fprintf(out, "project %s deleted\n", text(answer["name"]))
	}
	reportDeletedWorktrees(out, answer)
	return nil
}

// reportDeletedWorktrees names the worktree projects the cascade took with the
// main, the handler lists them in the answer. Deleting more than was named is
// how a directory disappears behind the user's back.
func reportDeletedWorktrees(out io.Writer, deleted map[string]any) {
	items, _ := deleted["worktrees"].([]any)
	var names []string
	for _, it := range items {
		if s := text(it); s != "" {
			names = append(names, s)
		}
	}
	if len(names) > 0 {
		fmt.Fprintf(out, "its worktree projects went with it: %s\n", strings.Join(names, ", "))
	}
}

// deleteManyHelp is the paragraph every delete command's help closes with.
func deleteManyHelp(plural string) string {
	return "\n\nSeveral " + plural + " in one call are one question, one approval and one note: " +
		"every one of them is deleted, a failure of one does not stop the others, and the note " +
		"names what went and each failure with its reason. With the question off each one " +
		"prints its own outcome."
}

// runDeleteMany deletes several targets of one kind in one request, so the
// user answers one question for all of them. Every target's outcome is
// printed, and the command fails when any of them failed.
func runDeleteMany(out io.Writer, opts inspectOptions, path, field string, targets []string) error {
	client, err := localapi.Dial(opts.stateDir, opts.assistantID)
	if err != nil {
		return err
	}
	form := url.Values{}
	for _, target := range targets {
		form.Add(field, strings.TrimSpace(target))
	}
	// The deletes run one after another, each with the bound one gets alone.
	answer, err := client.PostForm(path, form, actionTimeout*time.Duration(len(targets)))
	if err != nil {
		return err
	}
	if jsonBool(answer["pending"]) {
		_, err = io.WriteString(out, approvalLine(answer))
		return err
	}
	results, _ := answer["results"].([]any)
	failed := 0
	for _, item := range results {
		result, _ := item.(map[string]any)
		if reason, _ := result["error"].(string); reason != "" {
			failed++
			fmt.Fprintf(out, "%s not deleted: %s\n", text(result["name"]), reason)
			continue
		}
		fmt.Fprintln(out, text(result["deleted"]))
	}
	if failed > 0 {
		return fmt.Errorf("%d of %d not deleted", failed, len(results))
	}
	return nil
}

// approvalLine is what a command that asks the user first prints when the
// action waits for the approval. Without a question the command answers the
// way it answers for an action nobody has to approve.
func approvalLine(answer map[string]any) string {
	return text(answer["what"]) + " waits for the user's approval. A note lands in your thread once they decide; do not run it again.\n"
}

// projectPath is what the create form expects: the absolute directory. A name
// is resolved against the projects root, so a caller can say what the user
// says instead of repeating the layout. The root is expanded first, because
// the flag's default spells the home as `~`, which the server expands for its
// own flag at start and never for a path it is handed: joined raw, a name
// travelled as `~/projects/<name>` and the server answered that no such
// project exists.
func projectPath(projectsDir, project string) string {
	project = strings.TrimSpace(project)
	if project == "" || filepath.IsAbs(project) {
		return project
	}
	if expanded, err := filesystem.ExpandHome(projectsDir); err == nil {
		projectsDir = expanded
	}
	return filepath.Join(projectsDir, project)
}

func text(value any) string {
	s, _ := value.(string)
	if s == "" {
		return "?"
	}
	return s
}
