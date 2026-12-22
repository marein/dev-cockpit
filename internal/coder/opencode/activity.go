package opencode

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/marein/dev-cockpit/internal/coder"
)

// opencode records every session as rows in its database, so it can say what
// a session did without anybody looking at the screen. The screen carries the
// TUI's input line, and reading that as a message would turn whatever stands
// in it into words nobody said. The rows hold only what really happened, and
// every turn ends in a row of its own, idle, which says how it ended.

// activityQuery reads the tail of one session's conversation: the newest
// messages, each with its parts, projected down to what a reading needs. The
// projection is the bound that matters, a tool part carries its whole output
// in the row and none of that ever travels.
//
// Every row also carries what decides whether the turn is over: the newest
// message that opens, feeds or ends one (turn), and since when a subagent
// below the session works (subagent). A switch of the model or the agent and a
// command of the user are no turn and can stand behind its end. A subagent
// works in the background, its parent's turn ends meanwhile and starts again
// with the result.
//
// The session is the anchor, so a session without messages still answers one
// row and an unknown session answers none.
const activityQuery = recordTables + `, below(id, busy, idle) AS (` +
	`SELECT id, time_busy, time_idle FROM session_v2 WHERE parent_id = '%[1]s'` +
	` UNION SELECT c.id, c.time_busy, c.time_idle FROM session_v2 c JOIN below b ON c.parent_id = b.id)` +
	` SELECT t.type AS turn, t.time_created AS turnat,` +
	` json_extract(t.data,'$.outcome') AS outcome,` +
	` json_extract(t.data,'$.error.message') AS error,` +
	` (SELECT max(busy) FROM below WHERE idle IS NULL OR idle < busy) AS subagent,` +
	` m.id AS message, coalesce(m.seq > t.seq, 0) AS later,` +
	` ` + messageText + ` AS text,` +
	` p.type AS parttype,` +
	` json_extract(p.data,'$.text') AS parttext,` +
	` json_extract(p.data,'$.name') AS tool,` +
	` json_extract(p.data,'$.state.status') AS status` +
	` FROM session_v2 s` +
	` LEFT JOIN (SELECT type, seq, time_created, data FROM session_message WHERE session_id = '%[1]s'` +
	` AND type IN ('user','synthetic','skill','assistant','compaction','idle')` +
	` ORDER BY seq DESC LIMIT 1) t` +
	` LEFT JOIN shown m` +
	` LEFT JOIN parts p ON p.message_id = m.id AND p.type IN ('text','tool')` +
	` WHERE s.id = '%[1]s'` +
	` ORDER BY m.seq, p.ordinal`

type activityRow struct {
	Turn     string `json:"turn"`
	TurnAt   int64  `json:"turnat"`
	Outcome  string `json:"outcome"`
	Error    string `json:"error"`
	Subagent int64  `json:"subagent"`
	Message  string `json:"message"`
	Later    int    `json:"later"`
	Text     string `json:"text"`
	PartType string `json:"parttype"`
	PartText string `json:"parttext"`
	Tool     string `json:"tool"`
	Status   string `json:"status"`
}

// SessionActivity reports what a session last did and whether its turn is
// over, read from that session's rows.
func (p *Coder) SessionActivity(sessionID string, entries, budget int) (coder.Activity, error) {
	return p.sessions.activity(sessionID, entries, budget)
}

func (r *sessionRepository) activity(sessionID string, entries, budget int) (coder.Activity, error) {
	id, err := validSessionID(sessionID)
	if err != nil {
		return coder.Activity{}, err
	}
	if _, ok := r.dbStamp(); !ok {
		return coder.Activity{}, fmt.Errorf("This session has no record to read.")
	}
	native, err := validSessionID(r.nativeID(id))
	if err != nil {
		return coder.Activity{}, err
	}
	keep, line := coder.ActivityBounds(entries, budget)
	out, err := r.query(fmt.Sprintf(activityQuery, native, keep))
	if err != nil {
		return coder.Activity{}, fmt.Errorf("This session's record could not be read.")
	}
	var rows []activityRow
	if err := json.Unmarshal(out, &rows); err != nil {
		return coder.Activity{}, fmt.Errorf("This session's record could not be read.")
	}
	if len(rows) == 0 {
		return coder.Activity{}, fmt.Errorf(`No session "%s" was found.`, id)
	}
	return renderActivity(rows, line, budget), nil
}

// questionTool is the call that stands open until the user answered it. An
// open permission request leaves no mark in the store, its call only reads as
// running.
const questionTool = "question"

// renderActivity turns the rows into the lines a reader judges, newest last,
// with how the turn ended behind it where it did not succeed. The time
// of the newest message, or of the subagent a turn that ended still waits for,
// tells a turn left open by an earlier process from a running one, see
// coder.Activity.LastMessageAt.
func renderActivity(rows []activityRow, line, budget int) coder.Activity {
	var lines, tools []string
	flushTools := func() {
		if len(tools) > 0 {
			lines = append(lines, "coder ran "+strings.Join(tools, ", "))
			tools = nil
		}
	}
	turn := rows[0]
	ending := outcomeLine(turn)
	closeTurn := func() {
		flushTools()
		if ending != "" {
			lines = append(lines, ending)
			ending = ""
		}
	}
	current, asking := "", false
	for _, row := range rows {
		if row.Message == "" {
			continue
		}
		if row.Message != current {
			flushTools()
			if row.Later == 1 {
				closeTurn()
			}
			current, asking = row.Message, false
			if text := strings.TrimSpace(row.Text); text != "" {
				lines = append(lines, "user: "+coder.OneLine(text))
			}
		}
		switch row.PartType {
		case "text":
			if text := strings.TrimSpace(row.PartText); text != "" {
				lines = append(lines, "coder: "+coder.OneLine(text))
			}
		case "tool":
			if name := strings.TrimSpace(row.Tool); name != "" {
				tools = append(tools, name)
				asking = asking || name == questionTool && row.Status == "running"
			}
		}
	}
	closeTurn()

	activity := coder.Activity{
		Text:          coder.SpendActivityBudget(lines, line, budget),
		LastMessageAt: millis(turn.TurnAt),
		Empty:         turn.Turn == "" && current == "",
	}
	switch over := turn.Turn == "" || turn.Turn == "idle"; {
	case !over:
		activity.AwaitingApproval = asking
	case turn.Subagent > 0:
		activity.LastMessageAt = millis(turn.Subagent)
	default:
		activity.Finished = !activity.Empty
	}
	return activity
}

// outcomeLine says how a turn ended that did not succeed.
func outcomeLine(turn activityRow) string {
	switch turn.Outcome {
	case "failed":
		if turn.Error != "" {
			return "the turn failed: " + coder.OneLine(turn.Error)
		}
		return "the turn failed"
	case "interrupted":
		return "the turn was interrupted"
	}
	return ""
}
