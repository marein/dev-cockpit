package assistant

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/marein/dev-cockpit/internal/clirun"
	"github.com/marein/dev-cockpit/internal/statefile"
)

// askCondition asks a trigger's condition about the turn it holds. left is the
// AI turn the last process left for it, which ends here where it answers
// another question than the trigger asks now. A condition that was taken away
// answers nothing, see decide.
func (s *Service) askCondition(ctx context.Context, trigger Trigger, left *activeRun) conditionAnswer {
	if left != nil && !left.answers(trigger) {
		s.kill(left)
		<-left.done
		left = nil
	}
	switch trigger.Condition.Kind() {
	case ConditionNone:
		return conditionAnswer{}
	case ConditionScript:
		return s.askScript(ctx, trigger)
	case ConditionAI:
		return s.askAI(ctx, trigger, left)
	}
	return conditionAnswer{err: errors.New("this version does not know this kind of condition")}
}

// conditionDir is the workspace the trigger's task runs in, readied the way a
// turn readies it, so ./cockpit is there before the first turn ever ran.
func (s *Service) conditionDir(trigger Trigger) (string, error) {
	if trigger.Global() {
		if s.events.globalGone(trigger.ID) {
			return "", errors.New("the trigger is deleted")
		}
		if err := s.workdirs.PrepareTrigger(trigger.ID); err != nil {
			return "", err
		}
		return s.workdirs.TriggerWorkdir(trigger.ID)
	}
	if _, err := s.Get(trigger.Owner); err != nil {
		return "", err
	}
	if err := s.workdirs.Prepare(trigger.Owner); err != nil {
		return "", err
	}
	return s.workdirs.Workdir(trigger.Owner)
}

// askScript runs a condition's script: the events on stdin, the answer on
// stdout, exit 0 or it failed. It is a child of this process and ends with it,
// so the script a restart starts again never meets the one before.
//
// The file it runs from stands among the raw outputs of the turns, never in
// the workspace, whose files the guests of a shared link read. RunStore.Sweep
// takes one a dead process left.
func (s *Service) askScript(ctx context.Context, trigger Trigger) conditionAnswer {
	dir, err := s.conditionDir(trigger)
	if err != nil {
		log.Printf("assistant: the workspace for the condition of trigger %s: %v", trigger.ID, err)
		return conditionAnswer{err: errors.New("the workspace is not available")}
	}
	path, err := s.runs.Script(statefile.NewID(), trigger.Condition.Script)
	if err != nil {
		log.Printf("assistant: write the condition of trigger %s: %v", trigger.ID, err)
		return conditionAnswer{err: errors.New("the script could not be written")}
	}
	defer remove(path)
	out, errs := &clirun.Head{Max: conditionOutputCap}, &clirun.Tail{Max: conditionOutputCap}
	err = clirun.RunScript(ctx, clirun.Script{
		Path:      path,
		Dir:       dir,
		Env:       append(append(os.Environ(), "PWD="+dir), s.agent...),
		Stdin:     bytes.NewReader(conditionInput(trigger, trigger.Turn.Events)),
		Stdout:    out,
		Stderr:    errs,
		Timeout:   s.conditionTimeout,
		Contained: true,
	})
	if err != nil {
		return conditionAnswer{err: scriptFailure(err, trigger.Condition.Script), stderr: strings.TrimSpace(strings.ToValidUTF8(errs.String(), "\uFFFD"))}
	}
	return conditionAnswer{found: conditionFound(out.String())}
}

// scriptFailure is why a script failed in the words the user reads.
func scriptFailure(err error, script string) error {
	var slow clirun.TimeoutError
	var path *fs.PathError
	switch {
	case errors.As(err, &slow):
		return fmt.Errorf("the script ran longer than %.0f seconds and was stopped", slow.After.Seconds())
	case errors.As(err, &path):
		first, _, _ := strings.Cut(script, "\n")
		return fmt.Errorf("the script could not start, check its first line %s: %v", truncateRunes(first, 80), path.Err)
	}
	return fmt.Errorf("the script ended with %v", err)
}

// Script writes a script to run under that id, outside every workspace.
func (s *RunStore) Script(id, content string) (string, error) {
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return "", err
	}
	path := filepath.Join(s.dir, id+".script")
	return path, clirun.SaveScript(path, content)
}

// conditionStderr is the end of what a failed script wrote to stderr, as the
// code block its message shows. A fence inside would end the block early, so
// it is blunted.
func conditionStderr(stderr string) string {
	if stderr == "" {
		return ""
	}
	if over := utf8.RuneCountInString(stderr) - maxConditionErrorRunes; over > 0 {
		stderr = "…" + string([]rune(stderr)[over:])
	}
	return "```\n" + strings.ReplaceAll(stderr, "```", "` ` `") + "\n```"
}

// conditionFailureID names the message about the condition of a turn, apart
// from the answer that same turn still gets where a restart checks it again.
func conditionFailureID(turn string) string {
	return statefile.DerivedID(nil, "condition", turn)
}
