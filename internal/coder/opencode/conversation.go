package opencode

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/marein/dev-cockpit/internal/coder"
)

// SessionConversation hands over what was said in a session with its
// structure standing, for the copy view that renders it as bubbles. It reads
// the session's rows on every call, projected down to what a bubble shows. A tool part is a line of its turn that names the tool
// and what it was about, read from the arguments the projection carries.
func (p *Coder) SessionConversation(sessionID string) ([]coder.Message, error) {
	return p.sessions.conversation(sessionID)
}

// recordTables opens a query on one session's newest messages (shown) and
// their parts (parts), oldest first by seq and ordinal. Only conversation is
// shown: a turn's end, a compaction, a switch of the model or a subagent's
// result handed to the coder is opencode's bookkeeping, and a step without a
// word or a call yet says nothing. A session taken over from opencode 1 keeps
// the parts inside the message, any other in a table of their own with the
// message's content empty.
const recordTables = `WITH RECURSIVE shown AS (SELECT id, seq, type, time_created, data FROM session_message m` +
	` WHERE session_id = '%[1]s' AND (type IN ('user','shell','skill')` +
	` OR type = 'assistant' AND (json_array_length(data,'$.content') > 0 OR EXISTS (SELECT 1 FROM session_part p` +
	` WHERE p.message_id = m.id AND (p.type = 'tool' OR p.type = 'text' AND json_extract(p.data,'$.text') <> ''))))` +
	` ORDER BY seq DESC LIMIT %[2]d),` +
	` parts(message_id, ordinal, type, data) AS (` +
	`SELECT p.message_id, p.ordinal, p.type, p.data FROM shown m JOIN session_part p ON p.message_id = m.id` +
	` UNION ALL SELECT m.id, c.key, json_extract(c.value,'$.type'), c.value FROM shown m, json_each(m.data,'$.content') c)`

// messageText is what the user did in a message m: the words, the command run
// with a leading !, or the skill called by its name.
const messageText = `CASE m.type WHEN 'user' THEN json_extract(m.data,'$.text')` +
	` WHEN 'shell' THEN '! ' || json_extract(m.data,'$.command')` +
	` WHEN 'skill' THEN '/' || json_extract(m.data,'$.name') END`

// everyMessage is the limit of recordTables that sets none.
const everyMessage = -1

// conversationQuery reads one session's whole conversation, every message
// with its parts. The projection is the bound that matters: a tool part
// carries its whole output in the row, and of its arguments only the fields a
// tool line reads travel, each cut to projectedRunes. The session is the
// anchor, so an unknown session answers no row.
var conversationQuery = recordTables + ` SELECT m.id AS message, m.type AS type,` +
	` ` + messageText + ` AS text,` +
	` p.type AS parttype,` +
	` json_extract(p.data,'$.text') AS parttext,` +
	` json_extract(p.data,'$.name') AS tool,` +
	` ` + toolInputProjection() + ` AS input,` +
	` m.time_created AS created` +
	` FROM session_v2 s LEFT JOIN shown m` +
	` LEFT JOIN parts p ON p.message_id = m.id AND p.type IN ('text','tool')` +
	` WHERE s.id = '%[1]s'` +
	` ORDER BY m.seq, p.ordinal`

// projectedRunes bounds every argument a row carries: the line the view
// shows is shorter still, and a write's content or a patch never travels
// whole.
const projectedRunes = 400

// toolInputProjection builds the JSON object of a tool part's arguments that
// a tool line may read (coder.ToolLineFields), each cut to projectedRunes,
// so the table of which field says what stays in one place. The todo list is
// the one argument a cut would break, it travels as its length
// (coder.TodosField).
func toolInputProjection() string {
	var pairs []string
	for _, field := range coder.ToolLineFields() {
		pairs = append(pairs, fmt.Sprintf(`'%s', substr(json_extract(p.data,'$.state.input.%s'),1,%d)`, field, field, projectedRunes))
	}
	pairs = append(pairs, fmt.Sprintf(`'%s', json_array_length(json_extract(p.data,'$.state.input.%s'))`, coder.TodosField, coder.TodosField))
	return "CASE WHEN p.type = 'tool' THEN json_object(" + strings.Join(pairs, ", ") + ") END"
}

type conversationRow struct {
	Message  string `json:"message"`
	Type     string `json:"type"`
	Text     string `json:"text"`
	PartType string `json:"parttype"`
	PartText string `json:"parttext"`
	Tool     string `json:"tool"`
	// Input is a tool part's arguments as far as a tool line reads them,
	// Created the message's time in milliseconds.
	Input   string `json:"input"`
	Created int64  `json:"created"`
}

func (r *sessionRepository) conversation(sessionID string) ([]coder.Message, error) {
	id, err := validSessionID(sessionID)
	if err != nil {
		return nil, err
	}
	if _, ok := r.dbStamp(); !ok {
		return nil, coder.NoRecordYet("This session has no record to read.")
	}
	native, err := validSessionID(r.nativeID(id))
	if err != nil {
		return nil, err
	}
	out, err := r.query(fmt.Sprintf(conversationQuery, native, everyMessage))
	if err != nil {
		return nil, fmt.Errorf("This session's record could not be read.")
	}
	var rows []conversationRow
	if err := json.Unmarshal(out, &rows); err != nil {
		return nil, fmt.Errorf("This session's record could not be read.")
	}
	if len(rows) == 0 {
		return nil, coder.NoRecordYet(fmt.Sprintf(`No session "%s" was found.`, id))
	}
	return renderConversation(rows), nil
}

// renderConversation builds the messages in row order. opencode stores one
// assistant message per step, one step per tool round, so the rows of one
// turn are several messages; coder.TurnBuilder makes them one, from the
// user's words to the next ones, under the id of its first step. A message
// left with no parts is no message.
func renderConversation(rows []conversationRow) []coder.Message {
	var b coder.TurnBuilder
	for _, row := range rows {
		switch row.Type {
		case "assistant":
			if part, ok := rowPart(row); ok {
				b.AddPart(row.Message, millis(row.Created), part)
			}
		case "user", "shell", "skill":
			text := strings.TrimSpace(row.Text)
			if text == "" {
				continue
			}
			message := coder.Message{Role: coder.RoleUser, Parts: []coder.Part{{Kind: coder.PartText, Text: text}}}
			if row.Type != "user" {
				message.Kind = coder.KindCommand
			}
			b.Add(message, row.Message, millis(row.Created))
		}
	}
	return b.Messages()
}

// rowPart reads a row as a part of its message: a text, or a tool call as the
// line that says what it was about.
func rowPart(row conversationRow) (coder.Part, bool) {
	switch row.PartType {
	case "text":
		if text := strings.TrimSpace(row.PartText); text != "" {
			return coder.Part{Kind: coder.PartText, Text: text}, true
		}
	case "tool":
		if name := strings.TrimSpace(row.Tool); name != "" {
			return coder.Part{Kind: coder.PartTool, Tool: name, Text: coder.ToolLine(name, json.RawMessage(row.Input))}, true
		}
	}
	return coder.Part{}, false
}

func millis(at int64) time.Time {
	if at <= 0 {
		return time.Time{}
	}
	return time.UnixMilli(at)
}
