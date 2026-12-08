package git

import (
	"context"
	"fmt"
	"strings"
)

// Picked answers a copy of the reader whose suggested pair (see
// DefaultCompare) measures the branch HEAD is on against the base somebody
// picked for it, bases keyed by the branch as HeadBranch names it. A base is
// somebody's typing, so it is read only as Resolve takes a revision, and one
// git does not resolve or that shares no history with HEAD any more leaves
// the suggestion standing and is named as gone.
func (r *Repo) Picked(bases map[string]string) *Repo {
	w := *r
	w.picked = bases
	return &w
}

// HeadBranch names the branch HEAD is on by its name below refs/heads, the
// way git status names it, "" on a detached HEAD, which keeps its own pick.
func (r *Repo) HeadBranch(ctx context.Context) (string, error) {
	argv := []string{"symbolic-ref", "-q", "HEAD"}
	res, err := r.exec(ctx, argv[0], argv, 4096)
	switch {
	case err != nil:
		return "", err
	case res.exitCode == 1:
		return "", nil
	case res.exitCode != 0:
		return "", fmt.Errorf("git symbolic-ref: %s", strings.TrimSpace(string(res.stderr)))
	}
	return strings.TrimPrefix(strings.TrimSpace(string(res.stdout)), "refs/heads/"), nil
}

// pickedBase answers the base picked for the branch HEAD is on where it
// splits from HEAD (see SplitPoint), else the one picked as gone. Without
// picks it asks git nothing.
func (r *Repo) pickedBase(ctx context.Context) (base, gone string) {
	if len(r.picked) == 0 {
		return "", ""
	}
	branch, err := r.HeadBranch(ctx)
	if err != nil || r.picked[branch] == "" {
		return "", ""
	}
	pick := r.picked[branch]
	if _, _, err := r.SplitPoint(ctx, pick); err != nil {
		return "", pick
	}
	return pick, ""
}
