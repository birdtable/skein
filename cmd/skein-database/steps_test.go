package main

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/birdtable/skein/internal/adapters/databaseclient"
	"github.com/birdtable/skein/internal/adapters/proc"
	"github.com/birdtable/skein/internal/kernel/folder"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// A step of the databases has the program open each one on disk and ends it
// after, so the Engine finds the files free. With no database on disk there
// is none to name. One that is no database is named with why, and the ones
// after it are opened all the same.
//
// What it costs when this fails: an upgrade starts the Engine while another
// program holds its databases, or one torn file keeps a whole machine from
// its new release.
func TestAStepOfTheDatabasesLeavesTheFilesFree(t *testing.T) {
	t.Parallel()
	h := newHome(t)
	if names, err := folder.Databases(h.dirs); err != nil || len(names) != 0 {
		t.Fatalf("with none on disk: %q, %v", names, err)
	}
	s := h.starter(t)
	p, _ := up(t, s)
	if err := p.Open(t.Context(), spec.MachineDatabaseName); err != nil {
		t.Fatal(err)
	}
	torn, err := h.dirs.FleetDatabase("acme")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(torn), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(torn, []byte("no database"), 0o600); err != nil {
		t.Fatal(err)
	}
	names, err := folder.Databases(h.dirs)
	if want := []string{"fleet-acme", spec.MachineDatabaseName}; err != nil || !slices.Equal(names, want) {
		t.Fatalf("on disk: %q, %v, want %q", names, err, want)
	}
	broken, err := s.Step(t.Context(), names, "", proc.StopDatabase)
	if err != nil || len(broken) != 1 || broken[0].Name != "fleet-acme" || broken[0].Reason == "" {
		t.Errorf("broken %+v, %v, want fleet-acme alone, with why", broken, err)
	}
	if pid, held, err := databaseclient.Held(h.dirs.State); held || err != nil {
		t.Errorf("after the step process %d holds the lock: %t, %v", pid, held, err)
	}
}

// A refusal to step keeps its kind across the socket, so the command tells it
// from a database that is torn, also where the database did not close after.
//
// What it costs when this fails: a failed step reads as one broken database,
// and the new Engine starts on databases it could not step.
func TestAStepNotMadeIsToldFromATornDatabase(t *testing.T) {
	t.Parallel()
	for _, said := range []error{spec.ErrNotStepped, errors.Join(spec.ErrNotStepped, spec.ErrNotClosed)} {
		for range 50 { // the kinds are a map's, in no order
			if err := error(&spec.DatabaseRefusal{Kind: spec.RefusalOf(said).Kind}); !errors.Is(err, spec.ErrNotStepped) {
				t.Fatalf("%q reads as %q across the socket, want spec.ErrNotStepped", said, spec.RefusalOf(said).Kind)
			}
		}
	}
}

// Asked for the way back, the program sets each database that opens back to
// the older release's layout and ends. The next step forward then finds an
// older database, and copies it first as it does any.
//
// What it costs when this fails: a person who goes back starts an Engine that
// refuses every database, and there is no older command to mend them with.
func TestTheDatabasesAreSetBackOverTheSocket(t *testing.T) {
	t.Parallel()
	h := newHome(t)
	s := h.starter(t)
	p, _ := up(t, s)
	if err := p.Open(t.Context(), spec.MachineDatabaseName); err != nil {
		t.Fatal(err)
	}
	path, err := h.dirs.MachineDatabase()
	if err != nil {
		t.Fatal(err)
	}
	copied := func() bool { // the copy the next step forward keeps of version 4
		_, err := os.Stat(path + ".before-step-4")
		return err == nil
	}
	names := []string{spec.MachineDatabaseName}
	for _, back := range []string{"", "v0.7.0"} {
		if broken, err := s.Step(t.Context(), names, back, proc.StopDatabase); err != nil || len(broken) != 0 || copied() {
			t.Fatalf("back to %q: broken %+v, %v, copied %t", back, broken, err, copied())
		}
	}
	if _, held, err := databaseclient.Held(h.dirs.State); held || err != nil {
		t.Errorf("after the way back the lock is held: %t, %v", held, err)
	}
	if broken, err := s.Step(t.Context(), names, "", proc.StopDatabase); err != nil || len(broken) != 0 || !copied() {
		t.Errorf("forward again: broken %+v, %v, the older one copied: %t", broken, err, copied())
	}
	if _, err := s.Step(t.Context(), names, "v0.0.1", proc.StopDatabase); err == nil {
		t.Error("a release with no layout here is gone back to")
	}
}
