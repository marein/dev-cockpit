package trust

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func give(t *testing.T, s *Store, guest, key string, added bool) {
	t.Helper()
	if got, err := s.Give(guest, key); err != nil || got != added {
		t.Fatalf("%q trusts %s: %v %v", guest, key, got, err)
	}
}

func TestEverySideAnswersForItself(t *testing.T) {
	dir := t.TempDir()
	s := New(dir)
	give(t, s, "", "shop", true)
	give(t, s, "", "shop", false)
	give(t, s, "g1", "blog", true)
	s = New(dir)
	for _, tc := range []struct {
		guest, key string
		want       bool
	}{{"", "shop", true}, {"", "blog", false}, {"g1", "blog", true}, {"g1", "shop", false}, {"other", "blog", false}} {
		if s.Has(tc.guest, tc.key) != tc.want {
			t.Errorf("%q trusts %s, want %v", tc.guest, tc.key, tc.want)
		}
	}
	raw, err := os.ReadFile(filepath.Join(dir, "trust.json"))
	var kept map[string]map[string]any
	if err != nil || json.Unmarshal(raw, &kept) != nil || len(kept) != 2 || len(kept["owner"]) != 1 || len(kept["guests"]) != 1 {
		t.Fatalf("the file holds %s, %v", raw, err)
	}
}

func TestTakeReachesOneAnswerAlone(t *testing.T) {
	s := New(t.TempDir())
	for _, guest := range []string{"", "a"} {
		give(t, s, guest, "shop", true)
		give(t, s, guest, "blog", true)
	}
	take := func(guest, key string, want bool) {
		t.Helper()
		if taken, err := s.Take(guest, key); err != nil || taken != want {
			t.Fatalf("taking %s from %q: %v %v", key, guest, taken, err)
		}
	}
	take("", "shop", true)
	take("", "shop", false)
	take("nobody", "shop", false)
	take("a", "blog", true)
	left := map[string]bool{}
	for _, answer := range s.List() {
		if answer.Since.IsZero() {
			t.Errorf("%+v has no time", answer)
		}
		left[answer.Guest+"/"+answer.Key] = true
	}
	if len(left) != 2 || !left["/blog"] || !left["a/shop"] {
		t.Fatalf("left are %v", left)
	}
}

func TestForgetReachesEveryGuest(t *testing.T) {
	s := New(t.TempDir())
	for _, guest := range []string{"", "a", "b"} {
		give(t, s, guest, "shop", true)
		give(t, s, guest, "blog", true)
	}
	s.Forget("shop")
	s.Tidy(func(guest, _ string) bool { return guest != "b" })
	for _, guest := range []string{"", "a", "b"} {
		if s.Has(guest, "shop") || s.Has(guest, "blog") != (guest != "b") {
			t.Errorf("%q kept the wrong answers", guest)
		}
	}
}

func TestAFileThatCannotBeReadTrustsNobody(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "trust.json"), 0o755); err != nil {
		t.Fatal(err)
	}
	s := New(dir)
	if _, err := s.Give("", "shop"); err == nil || s.Has("", "shop") {
		t.Fatalf("an unreadable file answered %v", err)
	}
}
