package initfleet

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// The app's maker plans in the folder typed, ~ included, writes the roster
// skein fleet init would, and refuses a folder that is
// not there, holds a fleet already, or has a name no fleet can take.
//
// What it costs when this fails: the app writes a roster in another folder
// than the one it showed, or one with no version pinned.
func TestTheMakerWritesWhatInitWould(t *testing.T) {
	t.Parallel()
	home := isolate.TempDir(t)
	dir := filepath.Join(home, "acme")
	if err := os.Mkdir(dir, 0o750); err != nil {
		t.Fatal(err)
	}
	m := Maker{Home: home}
	if lines, err := m.Plan("~/acme", 2); err != nil || len(lines) != 3 || !strings.HasSuffix(lines[0], "run in tmux, at most 2 at once") || !strings.Contains(lines[2], `"me/acme", which stands in for yours`) {
		t.Fatalf("the plan is %q, %v", lines, err)
	}
	if name, shown, err := m.Check("~/acme"); err != nil || name != "acme" || shown != "~/acme" {
		t.Errorf("~/acme is %q at %q, %v", name, shown, err)
	}
	if err := m.Apply(t.Context(), "~/acme", 2); err != nil {
		t.Fatal(err)
	}
	want, err := Make(Options{Dir: isolate.TempDir(t), Project: "acme", Pin: DefaultPin, Team: 2})
	if err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(filepath.Join(dir, formation.FileName)); err != nil || string(got) != string(want.Body) {
		t.Errorf("the roster is not init's (%v):\n%s", err, got)
	}
	if err := os.Mkdir(filepath.Join(home, "2048-game"), 0o750); err != nil {
		t.Fatal(err)
	}
	for typed, want := range map[string]error{"~/gone": errNoFolder, "~/acme/" + formation.FileName: errFile, "~/acme": errTaken, "~/2048-game": errName} {
		if _, _, err := m.Check(typed); !errors.Is(err, want) {
			t.Errorf("%s is refused with %v, not %v", typed, err, want)
		}
		if _, err := m.Plan(typed, 1); !errors.Is(err, want) {
			t.Errorf("%s is planned in, or refused with %v, not %v", typed, err, want)
		}
	}
}

// A folder in the quotes Windows puts around a copied path is that folder, and
// one no name can hold is not there, in those words and not the system's.
//
// What it costs when this fails: a person pastes the path Explorer copied and
// reads six lines of the path joined to itself.
func TestTheMakerTakesAQuotedFolder(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(isolate.TempDir(t), "acme")
	if err := os.Mkdir(dir, 0o750); err != nil {
		t.Fatal(err)
	}
	if name, _, err := (Maker{}).Check(`"` + dir + `"`); err != nil || name != "acme" {
		t.Errorf("the quoted folder is %q, %v", name, err)
	}
	for _, bad := range []string{`"` + dir, dir + `-?`} {
		if _, _, err := (Maker{}).Check(bad); !errors.Is(err, errNoFolder) {
			t.Errorf("%s: %v, not that there is no such folder", bad, err)
		}
	}
}

// The fleet of the folder the app is opened in is told by its skein.toml, and
// a folder with none, or one that can't be read, has none.
//
// What it costs when this fails: the app says nothing of the fleet a person
// has just made there, or names one it only guessed at.
func TestTheMakerFindsThisFoldersFleet(t *testing.T) { //nolint:paralleltest // it changes the folder
	home := isolate.TempDir(t)
	dir := filepath.Join(home, "acme")
	if err := os.Mkdir(dir, 0o750); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)
	m := Maker{Home: home}
	if name, ok := m.Here(); ok {
		t.Errorf("an empty folder holds the fleet %q", name)
	}
	if err := m.Apply(t.Context(), dir, 2); err != nil {
		t.Fatal(err)
	}
	if name, ok := m.Here(); !ok || name != "acme" {
		t.Errorf("acme's own folder holds the fleet %q, %v", name, ok)
	}
	if err := os.WriteFile(filepath.Join(dir, formation.FileName), []byte("= broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	if name, ok := m.Here(); ok {
		t.Errorf("a broken roster holds the fleet %q", name)
	}
}
