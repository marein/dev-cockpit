package slack

import (
	"testing"
	"time"
)

// Slack pings the bot, and the library answers inside a read. A deadline an
// earlier write left behind must not fail that answer.
func TestOneConnectionStandsThroughAMinuteOfSlacksPings(t *testing.T) {
	f, apps := newFakeSlack(t), newFakeApps()
	s := started(t, t.TempDir(), f, apps, true)
	ws := f.waitConnected(t)
	dm(t, ws, testOwner, "before the pings", "1700000000.000100", "", nil)
	eventually(t, "an assistant started", func() bool { apps.mu.Lock(); defer apps.mu.Unlock(); return len(apps.starts) == 1 })
	begun := time.Now()
	for time.Since(begun) < 75*time.Second {
		select {
		case <-f.connected:
			t.Fatalf("the bot connected again after %v", time.Since(begun).Round(time.Second))
		case <-time.After(time.Second):
		}
		if st := s.Status(); st.State != StateConnected || st.Error != "" {
			t.Fatalf("after %v the status is %+v", time.Since(begun).Round(time.Second), st)
		}
	}
	f.mu.Lock()
	pings, opened := f.pings, f.calls["apps.connections.open"]
	f.mu.Unlock()
	if pings < 15 || opened != 1 {
		t.Fatalf("%d pings, %d connections opened", pings, opened)
	}
	dm(t, ws, testOwner, "after the pings", "1700000000.000200", "", nil)
	eventually(t, "a second assistant", func() bool { apps.mu.Lock(); defer apps.mu.Unlock(); return len(apps.starts) == 2 })
}
