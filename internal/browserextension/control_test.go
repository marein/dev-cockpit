package browserextension

import (
	"context"
	"sync"
	"testing"
	"time"
)

func controlToken(id, name string) Token {
	return Token{ID: id, Name: name, Kind: KindControl, ExpiresAt: time.Now().Add(time.Hour)}
}

type polled struct {
	cmd Command
	got bool
	err error
}

func poll(c *Control, t Token, on time.Time, tabs []Tab) chan polled {
	out := make(chan polled, 1)
	go func() {
		cmd, got, err := c.Poll(context.Background(), t, on, tabs)
		out <- polled{cmd, got, err}
	}()
	return out
}

func connected(c *Control, tokenID string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	l := c.links[tokenID]
	return l != nil && c.live(l)
}

func waitPolling(t *testing.T, c *Control, tokenID string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		c.mu.Lock()
		l := c.links[tokenID]
		standing := l != nil && l.polls > 0
		c.mu.Unlock()
		if standing {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("the poll never stood")
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestACommandGoesThroughThePollAndItsAnswerComesBack(t *testing.T) {
	c := NewControl()
	laptop := controlToken("t1", "Laptop")
	if _, err := c.Do(context.Background(), laptop.ID, Command{Op: OpOpen}); err != ErrNotConnected {
		t.Fatalf("a command without a browser: %v", err)
	}
	tabs := []Tab{{ID: 7, URL: "https://example.test/"}}
	first := poll(c, laptop, time.Time{}, tabs)
	waitPolling(t, c, laptop.ID)
	b, ok := c.Acting()
	if !ok || b.TokenID != laptop.ID || b.Name != "Laptop" || len(b.Tabs) != 1 || b.Tabs[0] != tabs[0] {
		t.Fatalf("the acting browser: %+v %v", b, ok)
	}
	var wg sync.WaitGroup
	var result Result
	var err error
	wg.Add(1)
	go func() {
		defer wg.Done()
		result, err = c.Do(context.Background(), laptop.ID, Command{Op: OpRead, Tab: 7})
	}()
	got := <-first
	if !got.got || got.err != nil || got.cmd.Op != OpRead || got.cmd.Tab != 7 || got.cmd.ID == "" {
		t.Fatalf("the poll got %+v", got)
	}
	if c.Answer("t2", got.cmd.ID, Result{}) || c.Answer(laptop.ID, "other", Result{}) {
		t.Fatal("an answer of another token or command was taken")
	}
	if !c.Answer(laptop.ID, got.cmd.ID, Result{Tab: 7, Title: "Shop"}) {
		t.Fatal("the answer was not taken")
	}
	wg.Wait()
	if err != nil || result.Title != "Shop" {
		t.Fatalf("the command answered %+v %v", result, err)
	}
	if c.Answer(laptop.ID, got.cmd.ID, Result{}) {
		t.Fatal("a command took two answers")
	}
}

func TestTheBrowserSwitchedOnLastActs(t *testing.T) {
	c := NewControl()
	laptop, desktop := controlToken("t1", "Laptop"), controlToken("t2", "Desktop")
	now := time.Now()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go c.Poll(ctx, desktop, now.Add(-time.Minute), nil)
	go c.Poll(ctx, laptop, now.Add(-2*time.Minute), nil)
	waitPolling(t, c, desktop.ID)
	waitPolling(t, c, laptop.ID)
	if b, ok := c.Acting(); !ok || b.TokenID != desktop.ID {
		t.Fatalf("the acting browser: %+v", b)
	}
	c.Off(desktop.ID)
	if connected(c, desktop.ID) {
		t.Fatal("a browser switched off is connected")
	}
	if b, ok := c.Acting(); !ok || b.TokenID != laptop.ID {
		t.Fatalf("the acting browser: %+v", b)
	}
}

func TestOffEndsWhatWaits(t *testing.T) {
	c := NewControl()
	laptop := controlToken("t1", "Laptop")
	first := poll(c, laptop, time.Time{}, nil)
	waitPolling(t, c, laptop.ID)
	done := make(chan error, 1)
	go func() {
		_, err := c.Do(context.Background(), laptop.ID, Command{Op: OpOpen, URL: "https://example.test/"})
		done <- err
	}()
	if got := <-first; !got.got {
		t.Fatalf("the poll got %+v", got)
	}
	second := poll(c, laptop, time.Time{}, nil)
	waitPolling(t, c, laptop.ID)
	c.Off(laptop.ID)
	if err := <-done; err != ErrOff {
		t.Fatalf("the waiting command ended with %v", err)
	}
	if got := <-second; got.err != ErrOff {
		t.Fatalf("the waiting poll ended with %+v", got)
	}
}

func TestACommandWaitsUntilItsAnswerItsCallerOrOff(t *testing.T) {
	c := NewControl()
	laptop := controlToken("t1", "Laptop")
	handOut := func(ctx context.Context) (string, chan error) {
		polled := poll(c, laptop, time.Time{}, nil)
		waitPolling(t, c, laptop.ID)
		done := make(chan error, 1)
		go func() {
			_, err := c.Do(ctx, laptop.ID, Command{Op: OpClick, Tab: 7})
			done <- err
		}()
		got := <-polled
		if !got.got || !c.Waits(laptop.ID, got.cmd.ID) {
			t.Fatalf("a command handed out does not wait: %+v", got)
		}
		if c.Waits("t2", got.cmd.ID) || c.Waits(laptop.ID, "other") || c.Waits(laptop.ID, "") {
			t.Fatal("another token's or another command's wait counts")
		}
		return got.cmd.ID, done
	}
	id, done := handOut(context.Background())
	c.Answer(laptop.ID, id, Result{Tab: 7})
	if <-done != nil || c.Waits(laptop.ID, id) {
		t.Fatal("an answered command still waits")
	}
	ctx, cancel := context.WithCancel(context.Background())
	id, done = handOut(ctx)
	cancel()
	if <-done != ErrNoAnswer || c.Waits(laptop.ID, id) {
		t.Fatal("a command whose caller gave up still waits")
	}
	id, done = handOut(context.Background())
	c.Off(laptop.ID)
	if <-done != ErrOff || c.Waits(laptop.ID, id) {
		t.Fatal("a command still waits after Off")
	}
}

func TestAStaleOrExpiredBrowserIsNotConnected(t *testing.T) {
	c := NewControl()
	now := time.Now()
	c.now = func() time.Time { return now }
	laptop := controlToken("t1", "Laptop")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, got, err := c.Poll(ctx, laptop, time.Time{}, nil); got || err != nil {
		t.Fatalf("an ended poll: %v %v", got, err)
	}
	if !connected(c, laptop.ID) {
		t.Fatal("a browser that just polled is not connected")
	}
	short, stop := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer stop()
	if _, err := c.Do(short, laptop.ID, Command{Op: OpOpen}); err != ErrNoAnswer {
		t.Fatalf("an unanswered command: %v", err)
	}
	now = now.Add(staleAfter)
	if _, ok := c.Acting(); ok {
		t.Fatal("a stale browser acts")
	}
	expired := laptop
	expired.ExpiresAt = now
	if _, _, err := c.Poll(context.Background(), expired, time.Time{}, nil); err != ErrExpired {
		t.Fatalf("an expired token polled: %v", err)
	}
	if connected(c, laptop.ID) {
		t.Fatal("an expired token is connected")
	}
}

func TestCommandsWaitInTheOrderTheyCameAndEachGetsItsOwnAnswer(t *testing.T) {
	c := NewControl()
	laptop := controlToken("t1", "Laptop")
	first := poll(c, laptop, time.Now(), nil)
	waitPolling(t, c, laptop.ID)
	results := make([]chan Result, 3)
	for i := range results {
		results[i] = make(chan Result, 1)
		go func(i int) {
			r, _ := c.Do(context.Background(), laptop.ID, Command{Op: OpRead, Tab: 10 + i})
			results[i] <- r
		}(i)
		deadline := time.Now().Add(5 * time.Second)
		for {
			c.mu.Lock()
			l := c.links[laptop.ID]
			n := len(l.queue) + len(l.pending)
			c.mu.Unlock()
			if n == i+1 || time.Now().After(deadline) {
				break
			}
			time.Sleep(5 * time.Millisecond)
		}
	}
	got := []Command{(<-first).cmd}
	for len(got) < 3 {
		next := <-poll(c, laptop, time.Now(), nil)
		got = append(got, next.cmd)
	}
	for i, cmd := range got {
		if cmd.Tab != 10+i {
			t.Fatalf("command %d was for tab %d", i, cmd.Tab)
		}
	}
	for i := len(got) - 1; i >= 0; i-- {
		if !c.Answer(laptop.ID, got[i].ID, Result{Tab: got[i].Tab}) {
			t.Fatalf("the answer to tab %d was not taken", got[i].Tab)
		}
	}
	for i, one := range results {
		if r := <-one; r.Tab != 10+i {
			t.Fatalf("the command for tab %d got the answer for tab %d", 10+i, r.Tab)
		}
	}
}

func TestACommandWaitsForAPollWhoseCallerStillWaits(t *testing.T) {
	c := NewControl()
	laptop := controlToken("t1", "Laptop")
	ctx, cancel := context.WithCancel(context.Background())
	gone := make(chan polled, 1)
	go func() {
		cmd, got, err := c.Poll(ctx, laptop, time.Time{}, nil)
		gone <- polled{cmd, got, err}
	}()
	waitPolling(t, c, laptop.ID)
	cancel()
	done := make(chan Result, 1)
	go func() {
		r, _ := c.Do(context.Background(), laptop.ID, Command{Op: OpRead, Tab: 4})
		done <- r
	}()
	if got := <-gone; got.got {
		t.Fatalf("a poll whose caller left took %+v", got.cmd)
	}
	next := <-poll(c, laptop, time.Time{}, nil)
	if !next.got || next.cmd.Tab != 4 || !c.Answer(laptop.ID, next.cmd.ID, Result{Tab: 4}) {
		t.Fatalf("the next poll got %+v", next)
	}
	if r := <-done; r.Tab != 4 {
		t.Fatalf("the command answered %+v", r)
	}
}
