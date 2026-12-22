package coder

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/marein/dev-cockpit/internal/terminal"
)

// ResolveResumable looks up a stored session by id.
func (s *Manager) ResolveResumable(rawID string) (Session, error) {
	id := strings.TrimSpace(rawID)
	if id == "" {
		return Session{}, errors.New("Coder identifier is required.")
	}
	for _, r := range s.visibleSessions() {
		if r.SessionID == id {
			return r, nil
		}
	}
	return Session{}, fmt.Errorf(`No inactive coder "%s" was found.`, id)
}

// Resume brings a stored session back to life.
func (s *Manager) Resume(rawID string) (Session, error) {
	stored, err := s.ResolveResumable(rawID)
	if err != nil {
		return Session{}, err
	}
	return s.resume(stored, true)
}

func (s *Manager) ResumeUnchecked(rawID string) (Session, error) {
	stored, err := s.ResolveResumable(rawID)
	if err != nil {
		return Session{}, err
	}
	return s.resume(stored, false)
}

func (s *Manager) resume(stored Session, checked bool) (Session, error) {
	if _, err := terminal.ValidateIdentifier(stored.SessionID); err != nil {
		return Session{}, fmt.Errorf(`Coder "%s" cannot be resumed: its identifier is not usable as a tmux session name.`, stored.SessionID)
	}
	if checked {
		launcher := LauncherFor(s.coder)
		if err := launcher.CheckModel(launcher.SessionModel(stored.SessionID)); err != nil {
			return Session{}, err
		}
	}
	if err := prepareResume(s.coder.SessionRuntime(), stored.SessionID); err != nil {
		return Session{}, err
	}
	for _, r := range s.Snapshot().Running {
		if r.Identifier == stored.SessionID {
			return Session{}, fmt.Errorf(`Coder "%s" already exists.`, stored.SessionID)
		}
	}
	pane, err := s.resumePane(stored.SessionID)
	if err != nil {
		return Session{}, err
	}
	cmd := s.coder.SessionRuntime().ResumeCommand(stored.SessionID, stored.CWD, true)
	s.trustWorkdir(stored.CWD)
	env := terminal.WithAgent(s.coder.SessionRuntime().Env(), s.agent)
	launched := time.Now()
	if err := s.tmux.NewSession(pane, stored.CWD, cmd, env); err != nil {
		return Session{}, err
	}
	if err := s.configureTerminal(pane); err != nil {
		return Session{}, err
	}
	if pane != stored.SessionID {
		if err := s.tmux.SetOption(pane, coderIDsOption, stored.SessionID); err != nil {
			return Session{}, err
		}
	}
	if err := s.tagCoderPane(pane, stored.Name, stored.CWD, launched); err != nil {
		return Session{}, err
	}
	s.Invalidate()
	return stored, nil
}

// DeleteResumable removes the stored session directory.
func (s *Manager) DeleteResumable(rawID string) (Session, error) {
	stored, err := s.ResolveResumable(rawID)
	if err != nil {
		return Session{}, err
	}
	for _, r := range s.Snapshot().Running {
		if r.Identifier == stored.SessionID {
			return Session{}, fmt.Errorf(`Cannot delete inactive coder "%s" while it is active.`, stored.Name)
		}
	}
	if err := s.coder.SessionRepository().DeleteSession(stored.SessionID); err != nil {
		return Session{}, err
	}
	s.Invalidate()
	return stored, nil
}
