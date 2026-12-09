package coder

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// A coder without it has no Hooks section and none of its routes.
type HookKeeper interface {
	HookRepository() HookRepository
}

func HookRepositoryOf(c Coder) HookRepository {
	if keeper, ok := c.(HookKeeper); ok {
		return keeper.HookRepository()
	}
	return nil
}

type HookRepository interface {
	List() ([]Hook, error)
	Find(id string) (Hook, error)
	Create(in HookInput) (Hook, error)
	Update(id string, in HookInput) (Hook, error)
	Delete(id string) (Hook, error)
	Scripts(id string) []HookScript
	Events() []string
}

type Hook struct {
	ID            string
	Event         string
	Matcher       string
	Type          string
	Command       string
	Timeout       int
	StatusMessage string
	Managed       bool
	Plugin        string
	Script        string
	Editable      bool
}

type HookScript struct {
	Path string
	Text string
	Note string
}

type HookInput struct {
	Event         string
	Matcher       string
	Command       string
	Timeout       string
	StatusMessage string
}

const HookCommandType = "command"

const (
	MaxHookCommandRunes = 4000
	MaxHookMatcherRunes = 200
	MaxHookStatusRunes  = 200
	MaxHookTimeout      = 86400
)

var (
	ErrHookNotFound = errors.New("This hook changed or is gone since the page was loaded.")
	ErrHookReadOnly = errors.New("This hook cannot be edited or deleted here.")
)

type HookFieldError struct {
	Field   string
	Message string
}

func (e *HookFieldError) Error() string { return e.Message }

func ValidateHook(in HookInput, events []string) (int, error) {
	if !slices.Contains(events, in.Event) {
		return 0, &HookFieldError{"event", "Pick one of the listed events."}
	}
	if strings.TrimSpace(in.Command) == "" {
		return 0, &HookFieldError{"command", "A command is required."}
	}
	if utf8.RuneCountInString(in.Command) > MaxHookCommandRunes {
		return 0, &HookFieldError{"command", fmt.Sprintf("At most %d characters.", MaxHookCommandRunes)}
	}
	if utf8.RuneCountInString(in.Matcher) > MaxHookMatcherRunes {
		return 0, &HookFieldError{"matcher", fmt.Sprintf("At most %d characters.", MaxHookMatcherRunes)}
	}
	if strings.ContainsFunc(in.Matcher, unicode.IsControl) {
		return 0, &HookFieldError{"matcher", "A matcher is one line without control characters."}
	}
	if utf8.RuneCountInString(in.StatusMessage) > MaxHookStatusRunes {
		return 0, &HookFieldError{"status_message", fmt.Sprintf("At most %d characters.", MaxHookStatusRunes)}
	}
	if strings.ContainsFunc(in.StatusMessage, unicode.IsControl) {
		return 0, &HookFieldError{"status_message", "A status message is one line without control characters."}
	}
	raw := strings.TrimSpace(in.Timeout)
	if raw == "" {
		return 0, nil
	}
	timeout, err := strconv.Atoi(raw)
	if err != nil || timeout < 1 || timeout > MaxHookTimeout {
		return 0, &HookFieldError{"timeout", fmt.Sprintf("A whole number of seconds from 1 to %d.", MaxHookTimeout)}
	}
	return timeout, nil
}
