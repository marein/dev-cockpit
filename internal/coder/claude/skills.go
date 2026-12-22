package claude

import (
	"context"
	"log"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/marein/dev-cockpit/internal/coder"
)

const (
	// skillsFresh is how long an answer of the CLI stands, so it is also how
	// long a plugin change can stay unseen.
	skillsFresh = 5 * time.Second
	// skillsRetry is the pause after an ask that failed.
	skillsRetry = 30 * time.Second
	// skillsPatience is how long a list waits for an ask that runs.
	skillsPatience = 3 * time.Second
	// skillsKept is when the answer for a workspace nobody lists is dropped.
	skillsKept = time.Hour
)

// assistantSkills lists the skills the claude CLI names for a workspace, and
// where it names none the ones in the user's skills folder.
type assistantSkills struct {
	home     string
	ask      func(ctx context.Context, workdir string) ([]coder.AssistantSkill, error)
	patience time.Duration

	mu    sync.Mutex
	asked map[string]*skillsAnswer
}

// skillsAnswer is the last ask for one workspace.
type skillsAnswer struct {
	skills []coder.AssistantSkill
	failed bool
	// folder is what the skills folder held when the ask began. A change there
	// asks again at once, so a skill saved in Settings shows on the next list.
	folder  []coder.AssistantSkill
	started time.Time
	ended   time.Time
	// running is closed when the ask ends, nil while none runs.
	running chan struct{}
}

func newAssistantSkills(home string) *assistantSkills {
	return &assistantSkills{home: home, ask: askSkills, patience: skillsPatience, asked: map[string]*skillsAnswer{}}
}

// List is the skills folder alone, the CLI's answer depends on a workspace.
func (s *assistantSkills) List() []coder.AssistantSkill {
	return coder.ScanAssistantSkills(coder.SkillScanOptions{
		Roots:                     []string{filepath.Join(claudeConfigDir(s.home), "skills")},
		ExcludeUserInvocableFalse: true,
	})
}

// ListIn implements coder.WorkspaceSkills. It runs one ask per workspace at a
// time and never waits for one longer than its patience: past that it answers
// the last good answer, else the skills folder, and the ask goes on for the
// next list.
func (s *assistantSkills) ListIn(workdir string) []coder.AssistantSkill {
	for {
		folder := s.List()
		s.mu.Lock()
		a := s.answerFor(workdir)
		if a.running == nil {
			if a.stands(folder) {
				defer s.mu.Unlock()
				return a.list(folder)
			}
			s.start(a, workdir, folder)
		}
		running, left := a.running, s.patience-time.Since(a.started)
		s.mu.Unlock()
		select {
		case <-running:
		case <-time.After(left):
			s.mu.Lock()
			defer s.mu.Unlock()
			return a.list(folder)
		}
	}
}

func (s *assistantSkills) answerFor(workdir string) *skillsAnswer {
	if a := s.asked[workdir]; a != nil {
		return a
	}
	maps.DeleteFunc(s.asked, func(_ string, a *skillsAnswer) bool {
		return a.running == nil && time.Since(a.ended) > skillsKept
	})
	a := &skillsAnswer{}
	s.asked[workdir] = a
	return a
}

func (s *assistantSkills) start(a *skillsAnswer, workdir string, folder []coder.AssistantSkill) {
	a.folder, a.started, a.running = folder, time.Now(), make(chan struct{})
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), skillsAskTimeout)
		defer cancel()
		skills, err := s.ask(ctx, workdir)
		if err != nil {
			log.Printf("claude skills: listing the skills folder alone, %v", err)
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		a.skills, a.failed, a.ended = skills, err != nil, time.Now()
		close(a.running)
		a.running = nil
	}()
}

func (a *skillsAnswer) stands(folder []coder.AssistantSkill) bool {
	if a.ended.IsZero() {
		return false
	}
	if a.failed {
		return time.Since(a.ended) < skillsRetry
	}
	return time.Since(a.ended) < skillsFresh && slices.Equal(a.folder, folder)
}

func (a *skillsAnswer) list(folder []coder.AssistantSkill) []coder.AssistantSkill {
	if a.failed || a.ended.IsZero() {
		return folder
	}
	return slices.Clone(a.skills)
}

func claudeConfigDir(home string) string {
	if dir := strings.TrimSpace(os.Getenv("CLAUDE_CONFIG_DIR")); dir != "" {
		return dir
	}
	return filepath.Join(home, ".claude")
}
