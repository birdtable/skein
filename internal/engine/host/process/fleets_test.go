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

// A fleet not owned is put on call by a Command: its worker is listed on
// call, in the environment the Command's caller ran in, for the Command's
// bound from the last one, and then not; a caller in another environment
// is refused while it is on call. An owned
// fleet's own worker answers its Commands, so it is never on call; another
// roster under an owned name, or a name on call with another, is refused;
// and a fleet owned once on call has its own worker in place of that one.
//
// What it costs when this fails: a fleet never handed over gets no worker
// for its Command, or one on call that never ends and makes rounds.
func TestAFleetNotOwnedIsOnCallForItsCommandsBound(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 12, 7, 9, 0, 0, 0, time.UTC)
	f := NewFleets(func() time.Time { return at })
	acme, tidy, other := roster(t, "skein.toml"), roster(t, "tidy.toml"), roster(t, "other.toml")
	env := map[string]string{"PATH": "/opt/tidy/bin:/usr/bin", "SKEIN_TMUX": "/opt/tmux"} // the caller's, as its Command carries it
	if _, err := f.Own(spec.Fleet{Name: "acme", File: acme}); err != nil {
		t.Fatal(err)
	}
	workers := func() []spec.Fleet {
		t.Helper()
		w, err := f.Workers()
		if err != nil {
			t.Fatal(err)
		}
		return w
	}
	if err := f.OnCall("tidy", tidy, env); err != nil {
		t.Fatalf("tidy on call: %v", err)
	}
	if err := f.OnCall("acme", acme, env); err != nil {
		t.Errorf("acme, owned, on call: %v, want nothing to do", err)
	}
	want := []spec.Fleet{{Name: "acme", File: acme}, {Name: "tidy", File: tidy, Env: env, OnCall: true}}
	if w := workers(); len(w) != 2 || !w[0].Same(want[0]) || !w[1].Same(want[1]) {
		t.Errorf("the workers: %+v, want %+v", w, want)
	}
	if err := f.OnCall("acme", other, env); !errors.Is(err, door.ErrHeld) {
		t.Errorf("acme on call from another roster: %v, want it held", err)
	}
	// off the list, a fleet's refusal names that cause and the line that hands it over
	offList := func(roster string) string {
		return "The Engine isn't keeping tidy, so nothing restarts its agents or brings them back after a reboot. In " + filepath.Dir(roster) + ", run: skein up --apply --watch"
	}
	if err := f.OnCall("tidy", other, env); err == nil || err.Error() != offList(other) {
		t.Errorf("tidy on call from another roster: %v, want %q", err, offList(other))
	}
	if err := f.OnCall("tidy", tidy, map[string]string{"PATH": "/usr/bin"}); err == nil || err.Error() != offList(tidy) {
		t.Errorf("tidy on call for a caller in another environment: %v, want %q", err, offList(tidy))
	}
	if err := f.OnCall("Tidy!", tidy, env); !errors.Is(err, door.ErrInvalid) {
		t.Errorf("a name skein.toml does not allow: %v", err)
	}

	at = at.Add(spec.EngineCommandBound - time.Second)
	if err := f.OnCall("tidy", tidy, env); err != nil { // the next Command renews it
		t.Fatal(err)
	}
	at = at.Add(spec.EngineCommandBound - time.Second)
	if w := workers(); len(w) != 2 || !w[1].OnCall {
		t.Errorf("a bound after the first Command and within the second's: %+v, want tidy on call", w)
	}
	at = at.Add(time.Second)
	if w := workers(); len(w) != 1 || w[0].Name != "acme" {
		t.Errorf("past the last Command's bound: %+v, want acme alone", w)
	}

	if err := f.OnCall("tidy", tidy, env); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Own(spec.Fleet{Name: "tidy", File: tidy}); err != nil {
		t.Fatal(err)
	}
	if w := workers(); len(w) != 2 || w[1].Name != "tidy" || w[1].OnCall {
		t.Errorf("tidy owned while on call: %+v, want its own worker, not on call", w)
	}
}
