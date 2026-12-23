package service

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/birdtable/skein/internal/tooling/isolate"
)

// Units are the labels of the unit files in the user's own unit folder, as
// UnitFile names them, whatever else the folder holds; a folder that is
// not there is no unit.
//
// What it costs when this fails: a unit skein wrote is never found to be
// removed, or a file that is no unit is taken for one.
func TestUnitsAreTheLabelsInTheUnitFolder(t *testing.T) {
	manages(t)
	home := isolate.TempDir(t)
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	h := New()
	if got, err := h.Units(); err != nil || len(got) != 0 {
		t.Fatalf("no unit folder: %v, %v", got, err)
	}
	engine, err := h.UnitFile(h.EngineLabel())
	if err != nil {
		t.Fatal(err)
	}
	acme, _ := h.UnitFile(h.Label("acme"))
	if err := os.MkdirAll(filepath.Dir(engine), 0o700); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{engine, acme, filepath.Join(filepath.Dir(engine), "notes.txt~")} {
		if err := os.WriteFile(p, []byte("x\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	got, err := h.Units()
	if err != nil || !slices.Contains(got, h.EngineLabel()) || !slices.Contains(got, h.Label("acme")) {
		t.Errorf("Units = %v, %v", got, err)
	}
	if h.linux() && len(got) != 3 || !h.linux() && len(got) != 2 {
		t.Errorf("Units = %v: a file that is no plist taken for a unit off Linux", got)
	}
}
