package process

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/engine/host/door"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// roster is a roster file of the test's own, in a folder of its own.
func roster(t *testing.T, name string) string {
	t.Helper()
	p := filepath.Join(testkit.ShortDir(t), name)
	if err := os.WriteFile(p, []byte("[project]\nname = \"acme\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

// A fleet is owned by name and roster file, since the clock's time; owned
// again with the same file it keeps its time, with another it is refused
// and left as it was; it is let go by name, and a fleet not owned is
// refused; the list is by name.
//
// What it costs when this fails: two rosters claim one fleet's name, or a
// let-go of the wrong name reads as done.
func TestFleetsOwnsAndLetsGoByName(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 12, 7, 2, 0, 0, 0, time.FixedZone("CET", 3600))
	f := NewFleets(func() time.Time { return at })
	acme, tidy, other := roster(t, "skein.toml"), roster(t, "tidy.toml"), roster(t, "other.toml")
	if got, err := f.Own(spec.Fleet{Name: "tidy", File: tidy}); err != nil || len(got) != 1 {
		t.Fatalf("own tidy: %v %v", got, err)
	}
	at = at.Add(time.Hour)
	got, err := f.Own(spec.Fleet{Name: "acme", File: acme})
	want := []spec.EngineFleet{{Name: "acme", File: acme, Since: time.Date(2026, 12, 7, 2, 0, 0, 0, time.UTC)}, {Name: "tidy", File: tidy, Since: time.Date(2026, 12, 7, 1, 0, 0, 0, time.UTC)}}
	if err != nil || len(got) != 2 || !reflect.DeepEqual(got[0], want[0]) || !reflect.DeepEqual(got[1], want[1]) {
		t.Fatalf("own acme: %v %v, want %v", got, err, want)
	}
	at = at.Add(time.Hour)
	if got, err := f.Own(spec.Fleet{Name: "acme", File: acme}); err != nil || !reflect.DeepEqual(got[0], want[0]) {
		t.Errorf("acme owned again: %v %v", got, err)
	}
	if _, err := f.Own(spec.Fleet{Name: "acme", File: other}); !errors.Is(err, door.ErrHeld) {
		t.Errorf("acme with another file: %v", err)
	}
	if o := f.Owned(); len(o) != 2 || !reflect.DeepEqual(o[0], want[0]) {
		t.Errorf("after the refusal: %v", o)
	}
	if got, err := f.LetGo("acme"); err != nil || len(got) != 1 || got[0].Name != "tidy" {
		t.Errorf("let acme go: %v %v", got, err)
	}
	if _, err := f.LetGo("acme"); !errors.Is(err, door.ErrNotOwned) {
		t.Errorf("acme let go twice: %v", err)
	}
}

// A name skein.toml does not allow, a roster file that is not an
// absolute, clean path, and one that is not a file there are refused as
// a fleet the engine can't own, and nothing is owned.
//
// What it costs when this fails: the engine owns a fleet no roster
// describes, and the round that reads it later fails far from the cause.
func TestFleetsRefusesAFleetItCannotOwn(t *testing.T) {
	t.Parallel()
	f := NewFleets(time.Now)
	file := roster(t, "skein.toml")
	for name, tc := range map[string][2]string{
		"a capital": {"Acme", file},
		"a slash":   {"a/b", file},
		"no name":   {"", file},
		"relative":  {"acme", "skein.toml"},
		"not clean": {"acme", filepath.Dir(file) + "/./skein.toml"},
		"not there": {"acme", filepath.Join(filepath.Dir(file), "gone.toml")},
		"a folder":  {"acme", filepath.Dir(file)},
	} {
		if _, err := f.Own(spec.Fleet{Name: tc[0], File: tc[1]}); !errors.Is(err, door.ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if o := f.Owned(); len(o) != 0 {
		t.Errorf("owned after the refusals: %v", o)
	}
}

// The keeper follows the list: a fleet put on it is owned with its listed
// environment, a new environment is taken, one taken off or listed with
// another roster is let go, its database closed; a list that can't be read
// changes nothing, and it and a fleet that can't be owned are each said
// once, not at every reading.
//
// What it costs when this fails: up hands a fleet to a running Engine and
// it runs no worker until a restart, or down takes one off and its worker
// runs on; or a list that can't be read fills the log every two seconds.
func TestFleetsFollowTheList(t *testing.T) {
	t.Parallel()
	o := &opened{}
	f := NewFleets(time.Now)
	f.open = func(name string) (FleetDatabase, error) { return o.Fleet(t.Context(), name) }
	var said []string
	say := func(format string, a ...any) { said = append(said, fmt.Sprintf(format, a...)) }
	acme, other := roster(t, "skein.toml"), roster(t, "other.toml")
	var listed []spec.Fleet
	var unread error
	read := func() ([]spec.Fleet, error) { return listed, unread }

	listed = []spec.Fleet{{Name: "acme", File: acme, Env: map[string]string{"A": "1"}}}
	f.follow(read, say)
	if w, _ := f.Workers(); len(w) != 1 || w[0].File != acme || w[0].Env["A"] != "1" || !slices.Contains(o.said(), "open acme") {
		t.Fatalf("a fleet put on the list: %v, %v", w, o.said())
	}
	listed[0].Env = map[string]string{"A": "2"}
	f.follow(read, say)
	if w, _ := f.Workers(); len(w) != 1 || w[0].Env["A"] != "2" {
		t.Errorf("a new environment on the list: %v", w)
	}
	listed[0].File = other
	f.follow(read, say)
	if w, _ := f.Workers(); len(w) != 1 || w[0].File != other || !slices.Contains(o.said(), "close acme") {
		t.Errorf("a fleet listed with another roster: %v, %v", w, o.said())
	}

	unread = errors.New("the disk is gone")
	listed = nil
	f.follow(read, say)
	f.follow(read, say)
	if w, _ := f.Workers(); len(w) != 1 || strings.Count(strings.Join(said, "\n"), "the disk is gone") != 1 {
		t.Errorf("a list that can't be read: %v, said %q", w, said)
	}
	unread = nil
	f.follow(read, say)
	if w, _ := f.Workers(); len(w) != 0 || o.said()[len(o.said())-1] != "close acme" {
		t.Errorf("a fleet taken off the list: %v, %v", w, o.said())
	}

	listed = []spec.Fleet{{Name: "tidy", File: filepath.Join(filepath.Dir(acme), "gone.toml")}}
	f.follow(read, say)
	f.follow(read, say)
	if w, _ := f.Workers(); len(w) != 0 || strings.Count(strings.Join(said, "\n"), "tidy is on the list of fleets this engine owns, and is not owned") != 1 {
		t.Errorf("a listed fleet that can't be owned: %v, said %q", w, said)
	}
}

// A Command gives a fleet not owned the worker every fleet has, not kept: it
// is listed as the first Command had it until the engine stops, and a
// Command from another shell or another copy of the roster changes nothing,
// since the worker runs each from its own. An owned fleet has its worker;
// another roster under an owned name is refused, and a name skein.toml does
// not allow. Owned once it has a worker, a fleet is listed once, kept, and
// let go it is not listed. Each owning and each letting go is told, so its
// worker is.
//
// What it costs when this fails: a fleet never handed over gets no worker
// for its Command, two of them, or one that is changed for another between
// two Commands.
func TestAFleetNotOwnedHasOneWorkerFromItsFirstCommandOn(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 12, 7, 9, 0, 0, 0, time.UTC)
	f := NewFleets(func() time.Time { return at })
	var told []string
	f.tellsKept(func(fleet string) { told = append(told, fleet) })
	acme, tidy, other := roster(t, "skein.toml"), roster(t, "tidy.toml"), roster(t, "other.toml")
	env := map[string]string{"PATH": "tidy-bin", "SKEIN_TMUX": "/box/tmux"} // the caller's, as its Command carries it
	if _, err := f.Own(spec.Fleet{Name: "acme", File: acme}); err != nil {
		t.Fatal(err)
	}
	lists := func(when string, want ...spec.Fleet) {
		t.Helper()
		w, err := f.Workers()
		if err != nil {
			t.Fatal(err)
		}
		if !slices.EqualFunc(w, want, func(a, b spec.Fleet) bool { return a.Same(b) && a.Kept == b.Kept }) {
			t.Errorf("%s: the workers %+v, want %+v", when, w, want)
		}
	}
	kept, reached := spec.Fleet{Name: "acme", File: acme, Kept: true}, spec.Fleet{Name: "tidy", File: tidy, Env: env}
	for _, c := range []spec.Fleet{reached, {Name: "acme", File: acme, Env: env}, {Name: "tidy", File: tidy, Env: map[string]string{"PATH": "box-bin"}}, {Name: "tidy", File: other, Env: env}} {
		if err := f.Reach(c.Name, c.File, c.Env); err != nil {
			t.Errorf("a Command of %s from %s: %v, want it to have its loop", c.Name, c.File, err)
		}
	}
	lists("after four Commands", kept, reached)
	f.keeping = &spec.KeepingBook{}
	for _, name := range []string{"acme", "tidy"} {
		f.keeping.Put(spec.Keeping{Fleet: name, State: spec.KeepingKept, Since: at})
	}
	if k := f.Keeping(); len(k) != 1 || k[0].Fleet != "acme" {
		t.Errorf("the fleets the engine says it keeps: %+v, want acme alone: nobody handed tidy over", k)
	}
	at = at.Add(24 * time.Hour)
	lists("a day on", kept, reached)
	if err := f.Reach("acme", other, env); !errors.Is(err, door.ErrHeld) {
		t.Errorf("acme from another roster: %v, want it held", err)
	}
	if err := f.Reach("Tidy!", tidy, env); !errors.Is(err, door.ErrInvalid) {
		t.Errorf("a name skein.toml does not allow: %v", err)
	}

	if _, err := f.Own(spec.Fleet{Name: "tidy", File: tidy, Env: env}); err != nil {
		t.Fatal(err)
	}
	reached.Kept = true
	lists("tidy owned", kept, reached)
	if _, err := f.LetGo("tidy"); err != nil {
		t.Fatal(err)
	}
	lists("tidy let go", kept)
	if want := []string{"acme", "tidy", "tidy"}; !slices.Equal(told, want) {
		t.Errorf("told %v, want %v: each owned and let go, and no Command", told, want)
	}
}

// Whatever moves the fleets that have a worker wakes the workers' reading,
// and what moves none does not: a fleet owned, its new environment, a held
// one handed over again, a Command's worker, a let-go, and a restore, which
// may bring another list. One that was refused brought none.
//
// What it costs when this fails: a fleet waits up to a minute for its
// worker, or the Engine at rest reads its list over and over.
func TestEachMoveOfTheFleetsWakesTheWorkersReading(t *testing.T) {
	t.Parallel()
	f := NewFleets(time.Now)
	acme, tidy := roster(t, "skein.toml"), roster(t, "tidy.toml")
	own := func(env map[string]string) func() error {
		return func() error { _, err := f.Own(spec.Fleet{Name: "acme", File: acme, Env: env}); return err }
	}
	reach := func() error { return f.Reach("tidy", tidy, nil) }
	again := func(state string) func() error { // acme as it is listed by then, its worker kept in state
		return func() error {
			f.keeping = &spec.KeepingBook{}
			f.keeping.Put(spec.Keeping{Fleet: "acme", State: state})
			return own(map[string]string{"PATH": "new-bin"})()
		}
	}
	for _, c := range []struct {
		what  string
		do    func() error
		wakes bool
	}{
		{"a fleet owned", own(nil), true},
		{"the same fleet owned again", own(nil), false},
		{"its new environment", own(map[string]string{"PATH": "new-bin"}), true},
		{"a held fleet handed over again", again(spec.KeepingHeld), true},
		{"a fleet whose worker runs handed over again", again(spec.KeepingKept), false},
		{"a Command's worker", reach, true},
		{"a second Command of it", reach, false},
		{"a read of the workers", func() error { _, err := f.Workers(); return err }, false},
		{"a let-go", func() error { _, err := f.LetGo("acme"); return err }, true},
		{"a restore refused", func() error { _, _ = f.Restore(t.Context(), "", "/b/machine"); return nil }, false}, // nothing restores yet
		{"a restore", func() error {
			f.upkeep = restores{o: &opened{}}
			_, err := f.Restore(t.Context(), "", "/b/machine")
			return err
		}, true},
	} {
		if err := c.do(); err != nil {
			t.Fatalf("%s: %v", c.what, err)
		}
		if got := woken(f); got != c.wakes {
			t.Errorf("%s wakes the workers' reading: %t, want %t", c.what, got, c.wakes)
		}
	}
}

// woken is whether f's workers' reading was woken since woken last looked.
func woken(f *Fleets) bool {
	select {
	case <-f.listed:
		return true
	default:
		return false
	}
}
