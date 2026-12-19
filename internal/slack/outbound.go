package slack

import (
	"encoding/json"
	"errors"
	"log"
	"net/url"
	"slices"
	"strings"
	"time"
)

// workingMark is the reaction that says a turn runs, on the message it
// answers.
const workingMark = "hourglass_flowing_sand"

// retryAfter is how long a thread waits after a post that failed on the way.
const retryAfter = 15 * time.Second

// delivery is what one thread is owed: the messages after the last one sent,
// up to the first that is still being written, and whether a turn runs, with
// the whole thread its posted questions are read against.
type delivery struct {
	tie      tie
	stamp    string
	working  bool
	todo     []Message
	messages []Message
}

// forward brings every tied assistant's thread to Slack: on every kick the
// threads that moved, once a minute all of them, so nothing a failed post
// held back waits for the next change.
func (r *session) forward() {
	r.scan(true)
	tick := time.NewTicker(time.Minute)
	defer tick.Stop()
	for {
		select {
		case <-r.ctx.Done():
			return
		case <-r.kick:
			r.scan(false)
		case <-tick.C:
			r.scan(true)
		}
	}
}

// scan reads what each thread is owed under the lock the inbound side sends
// under, so a message a member sent from Slack is known as theirs before it
// is read here, and posts it without the lock. A thread whose assistant is
// gone, that a removal cut loose or that the cockpit untied lets go: a reply
// there starts a new one, its questions and approvals show that they
// closed, and an untied one hears its last note. Then the questions and
// approvals each thread posted follow what changed, and the requests that
// wait are put to the members.
func (r *session) scan(all bool) {
	defer func() { r.first = false }()
	me := r.identity()
	waiting := r.svc.apps.Approvals()
	r.svc.mu.Lock()
	list, err := r.svc.readTies()
	untied, untiedErr := r.svc.readUntied()
	if err != nil || untiedErr != nil {
		r.svc.mu.Unlock()
		log.Printf("slack: the threads could not be read: %v", errors.Join(err, untiedErr))
		return
	}
	var stay, leaving []tie
	for _, t := range untied {
		if t.Team == me.Team {
			leaving = append(leaving, t)
		} else {
			stay = append(stay, t)
		}
	}
	if len(leaving) > 0 {
		if err := r.svc.writeUntied(stay); err != nil {
			log.Printf("slack: the untied threads could not be stored: %v", err)
			leaving = nil
		}
	}
	stamps := r.svc.apps.Stamps()
	var kept, gone []tie
	var work []delivery
	live := map[string]bool{}
	for _, t := range list {
		if t.Team != me.Team {
			kept = append(kept, t)
			continue
		}
		stamp, alive := stamps[t.Assistant]
		alive = alive && !t.Cut
		if alive && (all || r.stamps[t.Assistant] != stamp || openAsks(t)) {
			var thread Thread
			if thread, alive = r.svc.apps.Read(t.Assistant); alive {
				work = append(work, delivery{tie: t, stamp: stamp, working: thread.Working, todo: pending(t, thread.Messages), messages: thread.Messages})
			}
		}
		if !alive {
			gone = append(gone, t)
			continue
		}
		kept = append(kept, t)
		live[t.key()] = true
	}
	if len(gone) > 0 {
		if err := r.svc.writeTies(kept); err != nil {
			log.Printf("slack: the threads could not be stored: %v", err)
			gone = nil
		}
	}
	r.svc.mu.Unlock()
	for _, t := range gone {
		r.close(t)
		if t.Cut {
			log.Printf("slack: the Slack thread of the assistant %s is cut loose, %s acts with the bot no more", t.Assistant, t.With)
			continue
		}
		log.Printf("slack: the assistant %s is gone, its Slack thread starts a new one", t.Assistant)
	}
	for _, t := range leaving {
		r.close(t)
		if t.Note == "" {
			continue
		}
		if _, err := r.post(t.Channel, t.Thread, piece{text: t.Note}); err != nil {
			log.Printf("slack: the last note of an untied Slack thread could not be posted: %v", err)
		}
	}
	for _, d := range work {
		if !r.deliver(d) {
			return
		}
	}
	r.svc.mu.Lock()
	list, err = r.svc.readTies()
	r.svc.mu.Unlock()
	if err != nil {
		return
	}
	for _, t := range list {
		if !live[t.key()] {
			continue
		}
		if i := slices.IndexFunc(work, func(d delivery) bool { return d.tie.key() == t.key() }); i >= 0 {
			r.followAsks(t, work[i].messages)
		}
		r.followApprovals(t, waiting, false)
	}
	r.askMembers()
}

// close ends what a thread that lets go shows: the working mark, its
// questions and its approvals.
func (r *session) close(t tie) {
	delete(r.stamps, t.Assistant)
	if t.Working != "" {
		_ = r.react("reactions.remove", t.Channel, t.Working)
	}
	r.followAsks(t, nil)
	r.followApprovals(t, nil, true)
}

// pending is what follows the last message sent, in the order of the thread.
// A message that is gone from the thread, a retry took a failed answer away,
// is found by its time instead.
func pending(t tie, messages []Message) []Message {
	start := 0
	if t.Sent != "" {
		start = slices.IndexFunc(messages, func(m Message) bool { return m.ID == t.Sent }) + 1
		if start == 0 {
			start = len(messages)
			for i, m := range messages {
				if m.At.After(t.SentAt) {
					start = i
					break
				}
			}
		}
	}
	var out []Message
	for _, m := range messages[start:] {
		if !m.Settled {
			break
		}
		out = append(out, m)
	}
	return out
}

// deliver posts what a thread is owed and moves its mark, false when a post
// failed on the way and the rest waits for the next try. The files an answer
// links follow its text as one message more, the questions it asks one more
// after them. An answer to questions shows in their message, the working
// mark goes there.
func (r *session) deliver(d delivery) bool {
	key := d.tie.key()
	for _, m := range d.todo {
		if slices.Contains(d.tie.Skip, m.ID) {
			r.sent(key, m, "")
			continue
		}
		if m.Answers != "" {
			r.sent(key, m, askOf(d.tie, m.Answers))
			continue
		}
		pieces := compose(m, r.mention)
		files := r.sharable(d.tie.Assistant, m)
		ask := m.Kind == KindAnswer && m.Ask != nil
		steps := len(pieces)
		if len(files) > 0 {
			steps++
		}
		if ask {
			steps++
		}
		from := 0
		if d.tie.PartOf == m.ID {
			from = min(d.tie.Part, steps)
		}
		first := ""
		for k := from; k < steps; k++ {
			var ts string
			var err error
			switch {
			case k < len(pieces):
				ts, err = r.post(d.tie.Channel, d.tie.Thread, pieces[k])
			case k == len(pieces) && len(files) > 0:
				err = r.share(d.tie, files)
			default:
				if ts, err = r.postAsk(d.tie, m); err == nil {
					d.tie.Asks = append(d.tie.Asks, shown{ID: m.ID, TS: ts})
				}
			}
			if err != nil {
				switch r.judge(d.tie, err) {
				case outcomeRetry:
					return false
				case outcomeCut:
					return true
				}
			}
			if k == 0 {
				first = ts
			}
			if k < steps-1 {
				r.svc.mu.Lock()
				r.svc.changeTie(key, func(t *tie) { t.Part, t.PartOf = k+1, m.ID })
				r.svc.mu.Unlock()
			}
		}
		r.sent(key, m, first)
	}
	r.mark(key, d.working)
	r.stamps[d.tie.Assistant] = d.stamp
	return true
}

// sent moves the thread's mark of what reached Slack past m. A message
// written in the cockpit is what the next turn answers, the working mark
// goes on it.
func (r *session) sent(key string, m Message, ts string) {
	r.svc.mu.Lock()
	defer r.svc.mu.Unlock()
	r.svc.changeTie(key, func(t *tie) {
		t.Sent, t.SentAt, t.Part, t.PartOf = m.ID, m.At, 0, ""
		t.Skip = slices.DeleteFunc(t.Skip, func(id string) bool { return id == m.ID })
		if m.Kind == KindTyped && ts != "" {
			t.Prompt = ts
		}
	})
}

type outcome int

const (
	outcomePass outcome = iota
	outcomeRetry
	outcomeCut
)

// judge decides what a failed post means: a refused token stops the session,
// a thread Slack no longer has is cut loose, a piece Slack refuses even as
// plain text is passed over, anything else is tried again.
func (r *session) judge(t tie, err error) outcome {
	code := codeOf(err)
	switch {
	case refusedToken(err):
		wait := time.Duration(0)
		r.failed(&stopped{words: "Slack refused the bot token. Paste a new one.", at: AtBot}, &wait)
		return outcomeRetry
	case lostThread(code):
		r.svc.mu.Lock()
		if list, readErr := r.svc.readTies(); readErr == nil {
			_ = r.svc.writeTies(slices.DeleteFunc(list, func(x tie) bool { return x.key() == t.key() }))
		}
		r.svc.mu.Unlock()
		log.Printf("slack: the Slack thread of the assistant %s answered %s, it is cut loose", t.Assistant, code)
		return outcomeCut
	case code != "" && !transient(code):
		log.Printf("slack: a message of the assistant %s was refused with %s and is passed over", t.Assistant, code)
		return outcomePass
	}
	delay := retryAfter
	var slow *limited
	if errors.As(err, &slow) {
		delay = slow.wait
	}
	r.later(delay)
	return outcomeRetry
}

// later kicks the forwarder again after d, unless the session ended.
func (r *session) later(d time.Duration) {
	time.AfterFunc(d, func() {
		if r.ctx.Err() == nil {
			r.kicked()
		}
	})
}

func lostThread(code string) bool {
	switch code {
	case "channel_not_found", "not_in_channel", "is_archived", "restricted_action", "cannot_reply_to_message":
		return true
	}
	return false
}

// refused says Slack refused a call for good: no retry mends it.
func refused(err error) bool {
	code := codeOf(err)
	return code != "" && !transient(code) && !refusedToken(err)
}

func transient(code string) bool {
	return strings.HasPrefix(code, "status 5") || code == "internal_error" || code == "fatal_error" ||
		code == "service_unavailable" || code == "request_timeout" || code == "ratelimited"
}

// formatRefused is a refusal of the blocks, which the text alone mends.
func formatRefused(code string) bool {
	switch code {
	case "invalid_blocks", "invalid_blocks_format", "msg_blocks_too_long", "too_many_blocks", "invalid_arguments", "msg_too_long", "no_text":
		return true
	}
	return false
}

// post sends one piece into a thread and answers its ts.
func (r *session) post(channel, thread string, p piece) (string, error) {
	var blocks []block
	var lines []string
	if p.head != "" {
		blocks = append(blocks, contextLine(p.head))
		lines = append(lines, p.head)
	}
	if p.text != "" {
		blocks = append(blocks, section(p.text))
		lines = append(lines, p.text)
	}
	if p.tail != "" {
		blocks = append(blocks, contextLine(p.tail))
		lines = append(lines, p.tail)
	}
	return r.send(channel, thread, "", strings.Join(lines, "\n"), blocks)
}

// send posts blocks into a thread, or puts them in place of the message ts
// where one is named, and answers the message's ts. text is what a
// notification and a client without blocks read. Slack refusing the blocks
// gets the text alone, plain.
func (r *session) send(channel, thread, ts, text string, blocks []block) (string, error) {
	encoded, _ := json.Marshal(blocks)
	method := "chat.postMessage"
	fields := url.Values{"channel": {channel}, "text": {text}, "blocks": {string(encoded)}, "unfurl_links": {"false"}, "unfurl_media": {"false"}}
	if ts != "" {
		method = "chat.update"
		fields.Set("ts", ts)
	} else if thread != "" {
		fields.Set("thread_ts", thread)
	}
	var answer struct {
		TS string `json:"ts"`
	}
	err := r.api.call(r.ctx, method, r.tokens.Bot, fields, &answer)
	if err != nil && formatRefused(codeOf(err)) {
		fields.Set("blocks", "[]")
		if ts == "" {
			fields.Del("blocks")
		}
		fields.Set("mrkdwn", "false")
		err = r.api.call(r.ctx, method, r.tokens.Bot, fields, &answer)
	}
	if err != nil {
		return "", err
	}
	return answer.TS, nil
}

// ephemeral shows one sentence of the cockpit's to one person in a channel,
// in a thread where one is named, and to nobody else.
func (r *session) ephemeral(channel, user, thread, words string) {
	fields := url.Values{"channel": {channel}, "user": {user}, "text": {words}}
	if thread != "" {
		fields.Set("thread_ts", thread)
	}
	if err := r.api.call(r.ctx, "chat.postEphemeral", r.tokens.Bot, fields, nil); err != nil {
		log.Printf("slack: a note to one person could not be posted: %v", err)
	}
}

// mark puts the working mark on the message the running turn answers and
// takes it away once no turn runs.
func (r *session) mark(key string, working bool) {
	r.svc.mu.Lock()
	list, err := r.svc.readTies()
	r.svc.mu.Unlock()
	if err != nil {
		return
	}
	i := slices.IndexFunc(list, func(t tie) bool { return t.key() == key })
	if i < 0 {
		return
	}
	t := list[i]
	want := ""
	if working {
		want = t.Prompt
	}
	if want == t.Working {
		return
	}
	if t.Working != "" {
		if err := r.react("reactions.remove", t.Channel, t.Working); err != nil {
			return
		}
	}
	if want != "" {
		if err := r.react("reactions.add", t.Channel, want); err != nil {
			want = ""
		}
	}
	r.svc.mu.Lock()
	r.svc.changeTie(key, func(t *tie) { t.Working = want })
	r.svc.mu.Unlock()
}

// react adds or removes the working mark. A mark that already stands, or is
// already gone, is what was asked for.
func (r *session) react(method, channel, ts string) error {
	err := r.api.call(r.ctx, method, r.tokens.Bot, url.Values{"channel": {channel}, "timestamp": {ts}, "name": {workingMark}}, nil)
	switch codeOf(err) {
	case "already_reacted", "no_reaction", "message_not_found":
		return nil
	}
	return err
}
