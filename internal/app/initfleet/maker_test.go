package initfleet

import (
	"context"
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
	if lines, err := m.Plan("~/acme", 2); err != nil || len(lines) != 5 || !strings.HasSuffix(lines[0], "run in tmux, at most 2 at once") || !strings.Contains(lines[2], `"me/acme", which stands in for yours`) {
		t.Fatalf("the plan is %q, %v", lines, err)
	}
	if lines, _ := m.Plan("~/acme", 2); len(lines) == 5 && (!strings.Contains(lines[3], "skein fleet init") || !strings.Contains(lines[3], "plugin") || !strings.Contains(lines[4], "trust") || !strings.Contains(lines[4], "skein fleet start")) {
		t.Errorf("the plugin or the folders' trust is not said with the command that writes it: %q", lines[3:])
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

// A folder's own fleet is added by its roster's name, from the folder or the
// file typed, and the roster is left as it was. A folder with none, a roster
// that can't be read and a name another fleet has are refused, and nothing is
// made ready.
//
// What it costs when this fails: adding a fleet writes over its roster, or
// takes the name of another.
func TestTheMakerAddsAFleetThatIsThere(t *testing.T) {
	t.Parallel()
	home := isolate.TempDir(t)
	for _, name := range []string{"acme", "bare", "broken"} {
		if err := os.Mkdir(filepath.Join(home, name), 0o750); err != nil {
			t.Fatal(err)
		}
	}
	if err := (Maker{Home: home}).Apply(t.Context(), "~/acme", 2); err != nil {
		t.Fatal(err)
	}
	roster := filepath.Join(home, "acme", formation.FileName)
	was, err := os.ReadFile(roster)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "broken", formation.FileName), []byte("= broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	var readied []string
	m := Maker{Home: home, Ready: func(_ context.Context, roster string) error {
		readied = append(readied, roster)
		return nil
	}}
	for _, typed := range []string{"~/acme", "~/acme/" + formation.FileName} {
		if name, shown, err := m.Found(typed); err != nil || name != "acme" || shown != "~/acme" {
			t.Errorf("%s holds %q at %q, %v", typed, name, shown, err)
		}
		if err := m.Add(t.Context(), typed); err != nil {
			t.Errorf("%s is not added: %v", typed, err)
		}
	}
	if len(readied) != 2 || readied[0] != roster || readied[1] != roster {
		t.Errorf("made ready for %q, not twice for %s", readied, roster)
	}
	if now, err := os.ReadFile(roster); err != nil || string(now) != string(was) {
		t.Errorf("the roster changed (%v):\n%s", err, now)
	}
	readied = nil
	if err := m.Add(t.Context(), "~/bare"); !errors.Is(err, errNoRoster) {
		t.Errorf("a folder with no roster ends %v", err)
	}
	if err := m.Add(t.Context(), "~/broken"); err == nil {
		t.Error("a roster that can't be read is added")
	}
	taken := errors.New("a fleet called acme is registered already")
	m.Free = func(string, string) error { return taken }
	if err := m.Add(t.Context(), "~/acme"); !errors.Is(err, taken) || len(readied) != 0 {
		t.Errorf("a taken name ends %v, and made ready for %q", err, readied)
	}
}

// The fleet is written before the machine is made ready for it, at its own
// roster, and a machine that could not be is said with the line that goes on.
//
// What it costs when this fails: a fleet made in the app is on no list, and
// the app says it is set up.
func TestTheMakerReadiesTheMachineOnceTheFleetIsWritten(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(isolate.TempDir(t), "acme")
	if err := os.Mkdir(dir, 0o750); err != nil {
		t.Fatal(err)
	}
	asked := ""
	m := Maker{Ready: func(_ context.Context, roster string) error {
		if _, err := os.Stat(roster); err != nil {
			t.Errorf("asked for before the roster is there: %v", err)
		}
		asked = roster
		return errors.New("the Engine is down")
	}}
	err := m.Apply(t.Context(), dir, 1)
	if asked != filepath.Join(dir, formation.FileName) {
		t.Errorf("the machine is readied for %q", asked)
	}
	if err == nil || !strings.Contains(err.Error(), "the Engine is down") || !strings.Contains(err.Error(), "skein fleet init in "+dir) {
		t.Errorf("a machine not ready is said as %v", err)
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
