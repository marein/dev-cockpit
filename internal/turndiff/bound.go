package turndiff

import (
	"strings"
	"time"

	"github.com/marein/dev-cockpit/internal/git"
)

// bound turns git's answer into what is kept: every file counted, the first
// maxFiles listed, each patch cut at maxFilePatch on a line's end, and no
// patch at all once the turn's patches reached maxTurnPatch. A diff without
// files answers a turn without files.
func bound(diff git.TreeDiff, project string, at time.Time) Turn {
	turn := Turn{Project: project, At: at}
	if len(diff.Files) == 0 {
		return turn
	}
	turn.Files = make([]File, 0, min(len(diff.Files), maxFiles))
	budget := maxTurnPatch
	for _, f := range diff.Files {
		turn.Summary.Files++
		turn.Added += f.Added
		turn.Removed += f.Removed
		if len(turn.Files) == maxFiles {
			continue
		}
		file := File{Path: f.Path, From: f.From, Status: f.Status, Added: f.Added, Removed: f.Removed, Binary: f.Binary}
		patch := f.Patch
		if patch == "" && !f.Binary && f.Added+f.Removed > 0 {
			file.Cut = true
		}
		if len(patch) > maxFilePatch {
			patch, file.Cut = cutLines(patch, maxFilePatch), true
		}
		if len(patch) > budget {
			patch, file.Cut = "", true
		}
		budget -= len(patch)
		file.Patch = patch
		turn.Files = append(turn.Files, file)
	}
	turn.Cut = diff.Truncated
	return turn
}

// cutLines is the head of text up to limit bytes, ending on a whole line.
func cutLines(text string, limit int) string {
	head := text[:limit]
	if at := strings.LastIndexByte(head, '\n'); at >= 0 {
		return head[:at+1]
	}
	return ""
}
