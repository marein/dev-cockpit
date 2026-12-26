package project

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"
	"time"

	"github.com/marein/dev-cockpit/internal/clirun"
)

// PostScriptTimeout bounds a worktree's post script. The create request waits
// for it.
const PostScriptTimeout = 15 * time.Second

// postScriptOutputCap keeps the end of what a script writes, which is where a
// failure says why.
const postScriptOutputCap = 64 << 10

// PostScriptFile is the name of the worktree post script in the state
// directory, one script for every project.
const PostScriptFile = "worktree-post-script"

// PostScriptEnv names the variables a post script gets on top of the
// cockpit's environment, in the order of PostScriptVars.
var PostScriptEnv = []string{"DC_SOURCE_PROJECT", "DC_SOURCE_DIR", "DC_WORKTREE_DIR", "DC_WORKTREE_PROJECT", "DC_BRANCH"}

// PostScriptVars are the values of PostScriptEnv for one new worktree.
type PostScriptVars struct {
	Project, SourceDir, WorktreeDir, WorktreeProject, Branch string
}

func (v PostScriptVars) env() []string {
	values := []string{v.Project, v.SourceDir, v.WorktreeDir, v.WorktreeProject, v.Branch}
	env := make([]string, len(PostScriptEnv))
	for i, name := range PostScriptEnv {
		env[i] = name + "=" + values[i]
	}
	// TODO(v2.0.0): drop DC_PROJECT, released scripts still read it, new ones read DC_SOURCE_PROJECT.
	return append(env, "DC_PROJECT="+v.Project)
}

// PostScriptSummary is one line naming where a post script runs, its time
// bound and its variables.
func PostScriptSummary() string {
	return fmt.Sprintf("Runs in the new worktree, max %s, env: %s.", PostScriptTimeout, strings.Join(PostScriptEnv, " "))
}

// PostScriptRun is the outcome of one post script: stdout and stderr
// interleaved as written, and why it failed, empty when it exited 0.
type PostScriptRun struct {
	Output string
	Err    string
}

// ReadPostScript answers the script at path, empty when there is none.
func ReadPostScript(path string) string {
	data, _ := os.ReadFile(path)
	return string(data)
}

// SavePostScript stores content as the script at path, normalized and
// executable by the owner alone. Empty content removes the script.
func SavePostScript(path, content string) error {
	content, err := clirun.NormalizeScript(content)
	if err != nil {
		return err
	}
	if content == "" {
		if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		return nil
	}
	return clirun.SaveScript(path, content)
}

// RunPostScript executes the script at path inside dir, without a shell in
// front, its first line picks the interpreter. vars join the cockpit's own
// environment. It answers nil when there is no script. A script that lost its
// executable bit, as a restore by hand may leave it, gets it back first.
func RunPostScript(ctx context.Context, path, dir string, vars PostScriptVars) *PostScriptRun {
	info, err := os.Stat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	run := &PostScriptRun{}
	if err == nil && info.Mode().Perm()&0o100 == 0 {
		err = os.Chmod(path, 0o700)
	}
	if err != nil {
		run.Err = err.Error()
		return run
	}
	out := &clirun.Tail{Max: postScriptOutputCap}
	err = clirun.RunScript(ctx, clirun.Script{
		Path:    path,
		Dir:     dir,
		Env:     append(os.Environ(), vars.env()...),
		Stdout:  out,
		Stderr:  out,
		Timeout: PostScriptTimeout,
	})
	run.Output = out.String()
	if err != nil {
		run.Err = err.Error()
	}
	return run
}
