package process

import (
	"errors"
	"os"
	"path/filepath"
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
	if got, err := f.Own("tidy", tidy); err != nil || len(got) != 1 {
		t.Fatalf("own tidy: %v %v", got, err)
	}
	at = at.Add(time.Hour)
	got, err := f.Own("acme", acme)
	want := []spec.EngineFleet{{Name: "acme", File: acme, Since: time.Date(2026, 12, 7, 2, 0, 0, 0, time.UTC)}, {Name: "tidy", File: tidy, Since: time.Date(2026, 12, 7, 1, 0, 0, 0, time.UTC)}}
	if err != nil || len(got) != 2 || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("own acme: %v %v, want %v", got, err, want)
	}
	at = at.Add(time.Hour)
	if got, err := f.Own("acme", acme); err != nil || got[0] != want[0] {
		t.Errorf("acme owned again: %v %v", got, err)
	}
	if _, err := f.Own("acme", other); !errors.Is(err, door.ErrHeld) {
		t.Errorf("acme with another file: %v", err)
	}
	if o := f.Owned(); len(o) != 2 || o[0] != want[0] {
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
		if _, err := f.Own(tc[0], tc[1]); !errors.Is(err, door.ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if o := f.Owned(); len(o) != 0 {
		t.Errorf("owned after the refusals: %v", o)
	}
}
