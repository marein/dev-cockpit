package antigravity

import (
	"errors"
	"strings"

	"github.com/marein/dev-cockpit/internal/assistant"
)

// agy compacts a conversation on a turn whose whole prompt is /compact, and
// writes the summary as a checkpoint step (verified on 1.5.30). It compacts
// whatever it is given, a summary of a summary included, and a compaction
// costs about one answer, so the cockpit asks it nothing where no answer came
// since the conversation began or since its last compaction.
const compactCommand = "/compact"

const stepCheckpoint = "CHECKPOINT"

func (r *runner) CompactCommand(req assistant.TurnRequest) (assistant.Command, error) {
	if !req.Resume {
		return assistant.Command{}, errors.New("The conversation session does not exist.")
	}
	native, err := validSessionID(r.sessions.nativeID(req.SessionID))
	if err != nil {
		return assistant.Command{}, errors.New("The conversation session has no valid id.")
	}
	answered, err := answeredSinceCompaction(r.sessions.root, native)
	if err != nil {
		return assistant.Command{}, errors.New("agy's record of the conversation could not be read.")
	}
	if !answered {
		return assistant.Command{}, assistant.ErrNothingToCompact
	}
	if r.signedOut() {
		return assistant.Command{}, assistant.ErrNotLoggedIn
	}
	args, err := r.turnArgs(req)
	if err != nil {
		return assistant.Command{}, err
	}
	return assistant.Command{Name: "agy", Args: append(args, "--print="+compactCommand)}, nil
}

func answeredSinceCompaction(root, conversationID string) (bool, error) {
	path, err := transcriptPath(root, conversationID)
	if err != nil {
		return false, err
	}
	reader, done, err := openTranscript(path, 0)
	if err != nil {
		return false, err
	}
	defer done()
	answered := false
	err = eachStep(reader, func(s step) {
		switch {
		case s.Type == stepCheckpoint:
			answered = false
		case s.Type == stepAnswer && strings.TrimSpace(s.Content) != "":
			answered = true
		}
	})
	return answered, err
}
