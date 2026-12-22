package initfleet

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// The app's maker plans in the folder typed, ~ included, writes the roster
// skein init would, and refuses a folder that is not there.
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
	if lines, err := m.Plan("~/acme", 2); err != nil || len(lines) != 2 {
		t.Fatalf("the plan is %q, %v", lines, err)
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
	if _, err := m.Plan("~/gone", 1); err == nil {
		t.Error("a folder that is not there is planned in")
	}
}
