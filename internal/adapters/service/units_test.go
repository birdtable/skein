package service

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/birdtable/go-testkit"
)

// Units are the labels of the unit files in the user's own unit folder, as
// UnitFile names them, whatever else the folder holds; a folder that is
// not there is no unit.
//
// What it costs when this fails: a unit skein wrote is never found to be
// removed, or a file that is no unit is taken for one.
func TestUnitsAreTheLabelsInTheUnitFolder(t *testing.T) { //nolint:paralleltest // serial: the test process has one unit folder
	manages(t)
	h := New()
	if got, err := h.Units(); err != nil || len(got) != 0 {
		t.Fatalf("no unit folder: %v, %v", got, err)
	}
	engine, err := h.UnitFile(h.EngineLabel())
	if err != nil {
		t.Fatal(err)
	}
	acme, err := h.UnitFile(h.Label("acme"))
	if err != nil {
		t.Fatal(err)
	}
	putUnits(t, []byte("x\n"), engine, acme, filepath.Join(filepath.Dir(engine), "notes.txt~"))
	got, err := h.Units()
	if err != nil || !slices.Contains(got, h.EngineLabel()) || !slices.Contains(got, h.Label("acme")) {
		t.Errorf("Units = %v, %v", got, err)
	}
	if h.linux() && len(got) != 3 || !h.linux() && len(got) != 2 {
		t.Errorf("Units = %v: a file that is no plist taken for a unit off Linux", got)
	}
}

// putUnits writes body at each of paths, in the test process's own unit
// folder and never a person's, and takes them and the folder away after t.
func putUnits(t *testing.T, body []byte, paths ...string) {
	t.Helper()
	testkit.Isolated(t)
	for _, p := range paths {
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, body, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() {
		for _, p := range append(paths, filepath.Dir(paths[0])) {
			if err := os.Remove(p); err != nil {
				t.Error(err)
			}
		}
	})
}
