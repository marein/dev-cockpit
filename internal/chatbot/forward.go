package chatbot

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/marein/dev-cockpit/internal/markdown"
)

const (
	retryAfter = 15 * time.Second
	maxLinks   = 100
	// maxNamed keeps the line that names files below the limit of a post.
	maxNamed = 2500
)

// Bot is the core of one connection of a platform.
type Bot struct {
	c    *Core
	p    Platform
	ctx  context.Context
	kick chan struct{}
	// stamps are what the threads read when they were forwarded last, so a
	// kick reads only the ones that moved. The forwarder's alone.
	stamps   map[string]string
	first    bool
	askAgain time.Time
	told     map[string]bool
}

func (c *Core) Bot(ctx context.Context, p Platform) *Bot {
	return &Bot{c: c, p: p, ctx: ctx, kick: make(chan struct{}, 1), stamps: map[string]string{}, first: true, told: map[string]bool{}}
}

// Kick tells the bot that an assistant's thread moved. It takes no lock and
// never blocks: it is called while the bot sends into an assistant.
func (b *Bot) Kick() {
	select {
	case b.kick <- struct{}{}:
	default:
	}
}

// TellOnce writes words to the log the first time key comes up.
func (b *Bot) TellOnce(key, words string) {
	if b.told[key] {
		return
	}
	b.told[key] = true
	b.c.logf("%s", words)
}

// delivery is what one thread is owed, with the whole thread its posted
// questions are read against.
type delivery struct {
	tie      Tie
	stamp    string
	working  bool
	todo     []Message
	messages []Message
}

// Forward brings the tied threads to the platform: on a kick the ones that
// moved, once a minute all, so what a failed post held back goes on.
func (b *Bot) Forward() {
	b.scan(true)
	tick := time.NewTicker(time.Minute)
	defer tick.Stop()
	for {
		select {
		case <-b.ctx.Done():
			return
		case <-b.kick:
			b.scan(false)
		case <-tick.C:
			b.scan(true)
		}
	}
}

// scan reads what each thread is owed under the lock the inbound side sends
// under, so a message a member sent from the platform is known as theirs
// before it is read here, and posts it without the lock. A thread whose
// assistant is gone, that a removal cut loose or that the cockpit untied is
// let go, so a reply there starts a new one.
func (b *Bot) scan(all bool) {
	defer func() { b.first = false }()
	c, team := b.c, b.p.Team()
	waiting := c.apps.Approvals()
	c.mu.Lock()
	list, err := c.readTies(threads)
	was, untiedErr := c.readTies(untied)
	if err != nil || untiedErr != nil {
		c.mu.Unlock()
		c.logf("the threads could not be read: %v", errors.Join(err, untiedErr))
		return
	}
	leaving := slices.DeleteFunc(slices.Clone(was), func(t Tie) bool { return t.Team != team })
	if len(leaving) > 0 {
		if err := c.writeTies(untied, slices.DeleteFunc(was, func(t Tie) bool { return t.Team == team })); err != nil {
			c.logf("the untied threads could not be stored: %v", err)
			leaving = nil
		}
	}
	stamps := c.apps.Stamps()
	var kept, gone, unasked []Tie
	var work []delivery
	live := map[string]bool{}
	for _, t := range list {
		if t.Team != team {
			kept = append(kept, t)
			continue
		}
		if t.Wait != nil && !t.Cut {
			kept = append(kept, t)
			if t.Wait.Ask == "" {
				unasked = append(unasked, t)
			}
			continue
		}
		stamp, alive := stamps[t.Assistant]
		alive = alive && !t.Cut
		open := slices.ContainsFunc(t.Asks, func(a Shown) bool { return !a.Done })
		if alive && (all || b.stamps[t.Assistant] != stamp || open) {
			var thread Thread
			if thread, alive = c.apps.Read(t.Assistant); alive {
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
		if err := c.writeTies(threads, kept); err != nil {
			c.logf("the threads could not be stored: %v", err)
			gone = nil
		}
	}
	c.mu.Unlock()
	for _, t := range gone {
		b.close(t)
		if t.Wait != nil {
			c.logf("a message of %s that waited for its coder is let go, %s acts with the bot no more", t.Wait.By, t.With)
			continue
		}
		if t.Cut {
			c.logf("the %s %s of the assistant %s is cut loose, %s acts with the bot no more", c.name, c.thread, t.Assistant, t.With)
			continue
		}
		c.logf("the assistant %s is gone, its %s %s starts a new one", t.Assistant, c.name, c.thread)
	}
	for _, t := range leaving {
		b.close(t)
		if t.Note == "" {
			continue
		}
		if _, err := b.p.Post(t, Piece{Text: t.Note}); err != nil {
			c.logf("the last note of an untied %s %s could not be posted: %v", c.name, c.thread, err)
		}
	}
	for _, t := range unasked {
		if !b.askCoder(t) {
			return
		}
	}
	for _, d := range work {
		if !b.deliver(d) {
			return
		}
	}
	c.mu.Lock()
	list, err = c.readTies(threads)
	c.mu.Unlock()
	if err != nil {
		return
	}
	for _, t := range list {
		if !live[t.key()] {
			continue
		}
		if i := slices.IndexFunc(work, func(d delivery) bool { return d.tie.key() == t.key() }); i >= 0 {
			b.followAsks(t, work[i].messages)
		}
		b.followApprovals(t, waiting, false)
	}
	b.askMembers()
}

// close ends what a thread that is let go shows.
func (b *Bot) close(t Tie) {
	if t.Wait != nil {
		if t.Wait.Ask != "" {
			_ = b.p.ShowClosed(t, t.Wait.Ask, CoderQuestion, "No longer open.")
		}
		return
	}
	delete(b.stamps, t.Assistant)
	if t.Working != "" {
		_ = b.p.Mark(t, t.Working, false)
	}
	b.followAsks(t, nil)
	b.followApprovals(t, nil, true)
}

// pending is what follows the last message sent, in the order of the thread.
// A message that is gone from the thread, a retry took a failed answer away,
// is found by its time instead.
func pending(t Tie, messages []Message) []Message {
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

// deliver posts what a thread is owed, false when a post failed on the way
// and the rest waits. The files of a message follow its text, then the names of
// those not sent, then its questions. An answer to questions shows in their
// message. A deleted file does not change the number of steps, so a retry goes
// on where the last try stopped.
func (b *Bot) deliver(d delivery) bool {
	key := d.tie.key()
	for i, m := range d.todo {
		if slices.Contains(d.tie.Skip, m.ID) {
			b.sent(key, m, "")
			continue
		}
		if m.Answers != "" {
			b.sent(key, m, askOf(d.tie, m.Answers))
			continue
		}
		attached := m.Files
		m.Files = attached[:min(len(attached), MaxFiles)]
		pieces := b.p.Compose(m)
		text := len(pieces)
		if m.Kind == KindAnswer {
			pieces = append(pieces, Piece{Files: links(m)})
		}
		ask := m.Kind == KindAnswer && m.Ask != nil
		steps := len(pieces)
		if len(attached) > 0 {
			steps++
		}
		if ask {
			steps++
		}
		from := 0
		var behind []string
		if d.tie.PartOf == m.ID {
			from, behind = min(d.tie.Part, steps), slices.Clone(d.tie.Behind)
		}
		first := ""
		for k := from; k < steps; k++ {
			var ref string
			var err error
			switch {
			case k < len(pieces) && (k >= text || len(pieces[k].Files) > 0):
				if m.Kind == KindTyped && i == len(d.todo)-1 {
					b.mark(key, d.working)
				}
				var names []string
				if names, err = b.share(d.tie, pieces[k].Files); len(attached) > 0 {
					behind = append(behind, names...)
				}
			case k < len(pieces):
				ref, err = b.p.Post(d.tie, pieces[k])
			case k == len(pieces) && len(attached) > 0:
				err = b.nameBehind(d.tie, append(behind, names(attached[len(m.Files):])...))
			default:
				if ref, err = b.postAsk(d.tie, m); err == nil {
					d.tie.Asks = append(d.tie.Asks, Shown{ID: m.ID, TS: ref})
				}
			}
			if err != nil {
				if fault := b.judge(d.tie, err); fault == FaultLost {
					return true
				} else if fault != FaultRefused {
					return false
				}
			}
			if k == 0 {
				first = ref
			}
			if k < steps-1 {
				b.c.change(key, func(t *Tie) {
					t.Part, t.PartOf, t.Behind = k+1, m.ID, behind
					t.prompted(m, first)
				})
			}
		}
		b.sent(key, m, first)
	}
	b.mark(key, d.working)
	b.stamps[d.tie.Assistant] = d.stamp
	return true
}

// links are the first maxLinks links of an answer, each may name a file. An
// answer without links keeps their step too: a link with spaces in its path
// counts as one only while its file exists.
func links(m Message) []File {
	var out []File
	for i, link := range markdown.LinkTargets(m.Text) {
		if i == maxLinks {
			break
		}
		out = append(out, File{Name: link, Path: link})
	}
	return out
}

// share sends the first MaxFiles of files inside the assistant's workspace, by
// their real path. behind are the names of those not sent, all of them when the
// call failed.
func (b *Bot) share(t Tie, files []File) (behind []string, err error) {
	var paths []string
	named := map[string]string{}
	for _, f := range files {
		if len(paths) == MaxFiles {
			break
		}
		path, err := b.c.apps.File(t.Assistant, f.Path)
		if err != nil {
			behind = append(behind, f.Name)
		} else if named[path] == "" {
			paths, named[path] = append(paths, path), f.Name
		}
	}
	if len(paths) == 0 {
		return behind, nil
	}
	stayed, err := b.p.Share(t, paths)
	if err != nil {
		return names(files), err
	}
	for _, path := range stayed {
		behind = append(behind, named[path])
	}
	return behind, nil
}

func names(files []File) []string {
	var out []string
	for _, f := range files {
		out = append(out, f.Name)
	}
	return out
}

// nameBehind posts one line that names the files of a message not sent.
func (b *Bot) nameBehind(t Tie, files []string) error {
	if len(files) == 0 {
		return nil
	}
	_, err := b.p.Post(t, Piece{Tail: b.p.Escape(Cut("Files not sent: "+Flat(strings.Join(files, ", ")), maxNamed))})
	return err
}

// sent moves the thread's mark of what reached the platform past m. The
// working mark goes on a message written in the cockpit.
func (b *Bot) sent(key string, m Message, ref string) {
	b.c.change(key, func(t *Tie) {
		t.Sent, t.SentAt, t.Part, t.PartOf, t.Behind = m.ID, m.At, 0, "", nil
		t.Skip = slices.DeleteFunc(t.Skip, func(id string) bool { return id == m.ID })
		t.prompted(m, ref)
	})
}

// prompted moves the place of the working mark to ref, the first post of a
// message written in the cockpit. ref is empty where an earlier try posted it.
func (t *Tie) prompted(m Message, ref string) {
	if m.Kind == KindTyped && ref != "" {
		t.Prompt = ref
	}
}

// judge acts on a failed post: a refused credential stops the connection, a
// lost thread is cut loose, a refused piece passed over, the rest retried.
func (b *Bot) judge(t Tie, err error) Fault {
	c := b.c
	fault, wait := b.p.Judge(err)
	switch fault {
	case FaultStop:
		b.p.Halt()
	case FaultLost:
		c.mu.Lock()
		if list, readErr := c.readTies(threads); readErr == nil {
			_ = c.writeTies(threads, slices.DeleteFunc(list, func(x Tie) bool { return x.key() == t.key() }))
		}
		c.mu.Unlock()
		c.logf("the %s %s of the assistant %s is cut loose: %v", c.name, c.thread, t.Assistant, err)
	case FaultRefused:
		c.logf("a message of the assistant %s is passed over: %v", t.Assistant, err)
	default:
		if wait == 0 {
			wait = retryAfter
		}
		time.AfterFunc(wait, func() {
			if b.ctx.Err() == nil {
				b.Kick()
			}
		})
	}
	return fault
}

// refused says the platform refused a call for good: no retry mends it.
func (b *Bot) refused(err error) bool {
	fault, _ := b.p.Judge(err)
	return fault == FaultLost || fault == FaultRefused
}

// mark puts the working mark on the message the running turn answers.
func (b *Bot) mark(key string, working bool) {
	t, ok := b.c.find(key)
	want := ""
	if working {
		want = t.Prompt
	}
	if !ok || want == t.Working {
		return
	}
	if t.Working != "" {
		if err := b.p.Mark(t, t.Working, false); err != nil {
			return
		}
	}
	if want != "" {
		if err := b.p.Mark(t, want, true); err != nil {
			want = ""
		}
	}
	b.c.change(key, func(t *Tie) { t.Working = want })
}
