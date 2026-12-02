package git

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
)

// Fingerprint is what the poller compares between two rounds. It carries three
// parts, because they answer different questions and one of them is expensive
// to answer wrongly.
//
// Base is the commit HEAD points at, the one thing the editor's diff is built
// against. It moves on a commit and on nothing cheaper.
//
// Worktree is what the working copy looks like, the status output itself. It
// moves on every keystroke that reaches the disk, this editor's own saves
// included.
//
// From is the commit of the main branch DefaultCompare measures a branch
// against, empty where there is none. It moves on a pull or a fetch of that
// branch, which changes what the branch brought since it without touching the
// working copy. On the main branch itself the compare starts at a tag or at
// the commit before HEAD, which Base already covers.
//
// All empty means the directory is no repository, which is a state like any
// other and stays that way between rounds. "git could not be asked" is not that
// state, and Fingerprint says so with its second return value instead of
// answering the zero value: a round that failed knows nothing, and treating
// nothing as a change publishes a move that never happened, twice, once on the
// failure and once when the next healthy round finds the old value again.
type Fingerprint struct {
	Base     string
	Worktree string
	From     string
}

// Moved reports whether anything at all changed between two rounds.
func (f Fingerprint) Moved(other Fingerprint) bool {
	return f.Base != other.Base || f.Worktree != other.Worktree || f.From != other.From
}

// Glance is one status read with the fingerprint it makes: the summary a card
// of the working copy shows and the key under which whatever else was read of
// that working copy stays valid. Repo false is a directory without a
// repository.
type Glance struct {
	Repo    bool
	Summary Summary
	Print   Fingerprint
}

// Fingerprint reads all parts in one pass. Splitting them is what lets a
// client tell "somebody saved a file" from "the commit I am comparing against
// moved": the first needs a fresh status and nothing else, the second is the
// only reason to fetch the revision again.
func (r *Repo) Fingerprint(ctx context.Context) (Fingerprint, bool) {
	glance, ok := r.Glance(ctx)
	return glance.Print, ok
}

// Glance reads the summary and the fingerprint from one status call. ok is
// false when git could not be asked, which is no answer at all.
func (r *Repo) Glance(ctx context.Context) (Glance, bool) {
	if _, ok, err := r.resolveErr(ctx); !ok {
		// "This is no repository" is an answer and stays one between rounds.
		// "git could not be asked" is not, and it arrives here first: this is
		// the call every round starts with, so flattening the two would let a
		// stalled disk publish an empty fingerprint as a moved base, and the
		// next healthy round would publish the move back.
		if err != nil {
			return Glance{}, false
		}
		return Glance{}, true
	}
	status, err := r.run(ctx, statusArgs, nil)
	if err != nil {
		return Glance{}, false
	}
	// An empty base is the repository without a first commit, and git says so
	// with an exit code. A call that answered nothing at all says nothing
	// about HEAD either, and taking it for the unborn state would publish a
	// moved base on the failure and the move back on the recovery, which is
	// the one thing the second return value exists to prevent.
	base := ""
	head, err := r.run(ctx, []string{"rev-parse", "HEAD"}, nil)
	switch {
	case err == nil:
		base = strings.TrimSpace(string(head))
	case errors.Is(err, ErrNoAnswer):
		return Glance{}, false
	}
	main, err := r.mainRef(ctx)
	if err != nil {
		return Glance{}, false
	}
	work := sha256.Sum256(status)
	return Glance{
		Repo:    true,
		Summary: summaryOf(status),
		Print:   Fingerprint{Base: base, Worktree: hex.EncodeToString(work[:]), From: main.sha},
	}, true
}
