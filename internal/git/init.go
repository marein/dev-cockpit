package git

import (
	"context"
	"os"
	"slices"
	"strings"
)

// ownEmail is the address of the commits the cockpit makes as itself.
const ownEmail = "dev-cockpit@localhost"

// ownIdentity leaves the config of the user and the host out of a call and
// makes the cockpit its author. A missing identity, a signer, hooks, a template
// or a global ignore file would otherwise fail or change the first commit. HOME
// covers what GIT_CONFIG_GLOBAL does not, the ignore file and an older git.
var ownIdentity = []string{
	"GIT_CONFIG_NOSYSTEM=1",
	"GIT_ATTR_NOSYSTEM=1",
	"GIT_CONFIG_GLOBAL=" + os.DevNull,
	"HOME=" + os.DevNull,
	"XDG_CONFIG_HOME=" + os.DevNull,
	"GIT_AUTHOR_NAME=Dev Cockpit",
	"GIT_AUTHOR_EMAIL=" + ownEmail,
	"GIT_COMMITTER_NAME=Dev Cockpit",
	"GIT_COMMITTER_EMAIL=" + ownEmail,
}

// Works reports whether this host has a git that runs. It starts one, because
// macOS has a git on the path that only asks for the developer tools.
func (r *Repo) Works(ctx context.Context) bool {
	_, err := r.run(ctx, []string{"version"}, nil)
	return err == nil
}

// InitCommitted makes the directory a repository of its own on the branch main
// and commits everything in it. The commit is the same on every host, see
// ownIdentity, and nothing outside the directory is written.
func (r *Repo) InitCommitted(ctx context.Context, message string) error {
	w := *r
	w.timeout = commitTimeout
	w.env = ownIdentity
	for _, args := range [][]string{
		{"init", "--quiet"},
		{"symbolic-ref", "HEAD", "refs/heads/main"},
		{"add", "--all"},
		{"commit", "--quiet", "-m", message},
	} {
		if _, err := w.run(ctx, args, nil); err != nil {
			return err
		}
	}
	return nil
}

// BeganWith reports whether the history of the directory's repository goes back
// to a commit InitCommitted made with that message.
func (r *Repo) BeganWith(ctx context.Context, message string) bool {
	out, err := r.run(ctx, []string{"log", "--max-parents=0", "--format=%ae %s", "HEAD"}, nil)
	return err == nil && slices.Contains(strings.Split(strings.TrimSpace(string(out)), "\n"), ownEmail+" "+message)
}
