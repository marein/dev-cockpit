package setup

import (
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/marein/dev-cockpit/internal/settings"
)

type world struct {
	mu      sync.Mutex
	works   map[string]bool
	offered map[string]bool
	asked   []string
	changes int
	ended   int
	path    string
}

func (w *world) open() *Service {
	var items []Item
	for _, id := range []string{"one", "two", "three"} {
		items = append(items, Item{
			ID:      id,
			Offered: func() bool { return w.offered[id] },
			Works: func() bool {
				w.mu.Lock()
				defer w.mu.Unlock()
				w.asked = append(w.asked, id)
				if id == "three" {
					panic("the service is gone")
				}
				return w.works[id]
			},
		})
	}
	var tips []Tip
	for _, id := range []string{"tip-one", "tip-two", "tip-three"} {
		tips = append(tips, Tip{ID: id, Offered: func() bool { return w.offered[id] }})
	}
	return New(settings.New(w.path), items, tips, func(ended bool) {
		w.mu.Lock()
		defer w.mu.Unlock()
		w.changes++
		if ended {
			w.ended++
		}
	})
}

func open(s *Service) int {
	count := 0
	for _, state := range s.States() {
		if state.Open() {
			count++
		}
	}
	return count
}

func newWorld(t *testing.T) *world {
	return &world{works: map[string]bool{}, offered: map[string]bool{"one": true, "two": true, "three": true}, path: filepath.Join(t.TempDir(), "settings.json")}
}

func TestDoneStaysDone(t *testing.T) {
	w := newWorld(t)
	s := w.open()
	s.Check()
	if open(s) != 3 || w.changes != 0 {
		t.Fatalf("open %d after a check that found nothing, %d changes", open(s), w.changes)
	}
	w.works["one"] = true
	s.Check("two")
	if open(s) != 3 {
		t.Fatal("a check of another item asked this one")
	}
	s.Check("one")
	w.works["one"] = false
	w.asked = nil
	s.Check()
	if len(w.asked) != 2 || w.asked[0] != "two" || w.changes != 1 {
		t.Fatalf("asked %v after it was done, %d changes", w.asked, w.changes)
	}
	for _, again := range []*Service{s, w.open()} {
		if states := again.States(); !states[0].Done || states[1].Done || states[2].Done || open(again) != 2 {
			t.Fatalf("states %+v", states)
		}
	}
}

func TestHiddenItemsComeBackAndDoneWins(t *testing.T) {
	w := newWorld(t)
	s := w.open()
	for _, id := range []string{"one", "two", "two"} {
		if err := s.Hide(id); err != nil {
			t.Fatal(err)
		}
	}
	if open(s) != 1 || w.changes != 2 {
		t.Fatalf("open %d, %d changes", open(s), w.changes)
	}
	w.works["two"] = true
	s.Check("two")
	states := w.open().States()
	if !states[0].Hidden || !states[1].Done || states[1].Hidden || states[2].Hidden {
		t.Fatalf("states %+v", states)
	}
	if err := s.Hide("three"); err != nil {
		t.Fatal(err)
	}
	if err := s.Unhide("one"); err != nil {
		t.Fatal(err)
	}
	if again := w.open().States(); again[0].Hidden || !again[2].Hidden {
		t.Fatalf("states %+v after one is shown again", again)
	}
	for _, move := range []func(string) error{s.Hide, s.Unhide} {
		if err := move("nobody"); !errors.Is(err, ErrUnknown) {
			t.Fatalf("an unknown id answered %v", err)
		}
	}
}

func TestTheLastOpenItemDoneRingsOnce(t *testing.T) {
	w := newWorld(t)
	w.offered["three"], w.offered["tip-one"] = false, true
	rung := 0
	ring := func(ids []string) {
		if ids != nil {
			t.Fatalf("rang for %v", ids)
		}
		rung++
	}
	want := func(when string, rings, ends int) {
		t.Helper()
		if rung != rings || w.ended != ends {
			t.Fatalf("%s it rang %d times and ended %d times, want %d and %d", when, rung, w.ended, rings, ends)
		}
	}
	move := func(move func(string) error, id string) {
		t.Helper()
		if err := move(id); err != nil {
			t.Fatal(err)
		}
	}
	w.works["one"], w.works["two"] = true, true
	s := w.open()
	s.Check()
	s.Meet(ring)
	want("with everything working from the start", 0, 1)

	w.path = filepath.Join(t.TempDir(), "settings.json")
	w.works["two"] = false
	s = w.open()
	s.Meet(ring)
	s.Check()
	want("with one open", 0, 1)
	move(s.Hide, "two")
	want("with the last one hidden", 0, 2)
	w.works["two"] = true
	s.Check()
	want("with a hidden one done", 0, 2)

	w.path = filepath.Join(t.TempDir(), "settings.json")
	s = w.open()
	s.Meet(ring)
	var both sync.WaitGroup
	for _, id := range []string{"one", "two"} {
		both.Add(1)
		go func() { defer both.Done(); s.Check(id) }()
	}
	both.Wait()
	want("with the last two done at once", 1, 3)
	move(s.ReadTip, "tip-one")
	s.Check()
	s = w.open()
	s.Check()
	s.Meet(ring)
	want("after a read tip and a restart", 1, 3)

	w.offered["three"] = true
	w.path = filepath.Join(t.TempDir(), "settings.json")
	s = w.open()
	s.Meet(ring)
	move(s.Hide, "three")
	s.Check()
	move(s.Unhide, "three")
	want("with one shown again", 2, 4)
}

func TestWhatIsNotOfferedIsAbsent(t *testing.T) {
	w := newWorld(t)
	w.offered["one"], w.works["one"] = false, true
	s := w.open()
	s.Check()
	if states := s.States(); len(states) != 2 || states[0].ID != "two" || open(s) != 2 {
		t.Fatalf("states %+v", states)
	}
	if err := s.Hide("one"); !errors.Is(err, ErrUnknown) {
		t.Fatalf("hiding what is not offered answered %v", err)
	}
	var none *Service
	none.Check()
	if open(none) != 0 {
		t.Fatal("no setup has open items")
	}
}

func TestAnUpdatesItemsRingOnce(t *testing.T) {
	w := newWorld(t)
	w.offered["two"], w.offered["three"] = false, false
	var rung []string
	ring := func(ids []string) { rung = append(rung, strings.Join(ids, " ")) }
	s := w.open()
	s.Meet(ring)
	s.Meet(ring)
	if len(rung) != 0 {
		t.Fatalf("the first start rang %q", rung)
	}
	if err := s.Hide("one"); err != nil {
		t.Fatal(err)
	}

	w.offered["two"], w.offered["three"] = true, true
	s = w.open()
	if open(s) != 2 {
		t.Fatalf("%d open with what the update added", open(s))
	}
	s.Meet(func(ids []string) {
		if known := settings.New(w.path).Get(knownKey); known != "one" {
			t.Fatalf("%q is stored before it rang", known)
		}
		ring(ids)
	})
	s.Meet(ring)
	w.open().Meet(ring)
	if !slices.Equal(rung, []string{"two three"}) {
		t.Fatalf("rang %q", rung)
	}
}

func TestWhatIsDoneOrHiddenDoesNotRing(t *testing.T) {
	w := newWorld(t)
	store := settings.New(w.path)
	store.Set(knownKey, "three,gone")
	store.Set(hiddenKey, "two")
	w.works["one"] = true
	s := w.open()
	s.Check()
	s.Meet(func(ids []string) { t.Fatalf("rang %v", ids) })
	if known := store.Get(knownKey); known != "three,gone,one,two" {
		t.Fatalf("known %q", known)
	}
}

func TestReadTipsStayReadAndCountForNothing(t *testing.T) {
	w := newWorld(t)
	w.offered["tip-two"], w.offered["tip-three"] = true, true
	s := w.open()
	if got := s.Tips(); !slices.Equal(got, []TipState{{ID: "tip-two"}, {ID: "tip-three"}}) {
		t.Fatalf("fresh tips %+v", got)
	}
	for _, id := range []string{"tip-one", "one", ""} {
		if err := s.ReadTip(id); !errors.Is(err, ErrUnknown) {
			t.Fatalf("reading %q answered %v", id, err)
		}
	}
	if err := s.ReadTip("tip-two"); err != nil {
		t.Fatal(err)
	}
	if err := s.ReadTip("tip-two"); err != nil || w.changes != 1 {
		t.Fatalf("reading it again answered %v, %d changes", err, w.changes)
	}
	for _, again := range []*Service{s, w.open()} {
		if got := again.Tips(); !slices.Equal(got, []TipState{{ID: "tip-two", Read: true}, {ID: "tip-three"}}) || open(again) != 3 {
			t.Fatalf("tips %+v, %d items open", got, open(again))
		}
	}
}
