package opencode

import (
	"context"
	"fmt"
	"log"
	"regexp"
	"slices"
	"strconv"
	"time"

	"github.com/marein/dev-cockpit/internal/coder"
)

// minimumVersion is the oldest opencode the cockpit runs. OpenCode 2 replaced
// the server API, the store and the start flags of version 1.
var minimumVersion = []int{2, 6, 4}

var versionPattern = regexp.MustCompile(`(\d+)\.(\d+)\.(\d+)`)

// Unusable implements coder.UsabilityChecking. Only a version known to be too
// old is refused. A CLI that names none, like a build of its own or one that did
// not answer in time, is taken.
func (p *Coder) Unusable() string {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	out, err := coder.RunListCommand(ctx, 1<<16, "opencode", "--version")
	if err != nil {
		log.Printf("opencode: the installed version could not be read: %v", err)
		return ""
	}
	return tooOld(out)
}

func tooOld(printed string) string {
	match := versionPattern.FindStringSubmatch(printed)
	if match == nil {
		return ""
	}
	installed := make([]int, len(minimumVersion))
	for i := range installed {
		n, err := strconv.Atoi(match[i+1])
		if err != nil {
			return ""
		}
		installed[i] = n
	}
	if slices.Compare(installed, minimumVersion) >= 0 {
		return ""
	}
	return fmt.Sprintf("OpenCode %s is too old. The cockpit needs %d.%d.%d or newer. Update OpenCode and restart the cockpit.",
		match[0], minimumVersion[0], minimumVersion[1], minimumVersion[2])
}
