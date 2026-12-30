//go:build cgo

package store

import (
	"slices"
	"testing"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// The Engine's list of fleets is the machine database's engine_fleets rows:
// what up hands it and down takes back, by name, each roster by its full
// path with its worker's environment, and kept when the database is opened
// again.
//
// What it costs when this fails: the Engine runs no worker for a fleet a
// person handed it, keeps one a person took back, or forgets its fleets at
// a restart.
func TestTheEnginesFleetsAreRowsOfTheMachine(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	d := paths.Dirs{State: isolate.TempDir(t)}
	w, err := OpenMachineWriter(ctx, d)
	if err != nil {
		t.Fatal(err)
	}
	list := w.FleetList()
	if got, err := list.Read(ctx); err != nil || len(got) != 0 {
		t.Fatalf("a new database's list: %v, %v", got, err)
	}
	if _, err := list.Hand(ctx, spec.Fleet{Name: "acme", File: "skein.toml"}); err == nil {
		t.Error("a roster by a relative path was listed")
	}
	acme, tidy := spec.Fleet{Name: "acme", File: "/srv/acme/skein.toml"}, spec.Fleet{Name: "tidy", File: "/srv/tidy/skein.toml"}
	for _, f := range []spec.Fleet{tidy, acme} {
		if changed, err := list.Hand(ctx, f); err != nil || !changed {
			t.Fatalf("Hand(%v) = %v, %v", f, changed, err)
		}
	}
	if changed, err := list.Hand(ctx, acme); err != nil || changed {
		t.Errorf("handing acme again changed the list: %v, %v", changed, err)
	}
	if got, err := list.Read(ctx); err != nil || !slices.EqualFunc(got, []spec.Fleet{acme, tidy}, spec.Fleet.Same) {
		t.Errorf("Read = %v, %v", got, err)
	}
	moved := spec.Fleet{Name: "tidy", File: tidy.File, Env: map[string]string{"CLAUDE_CONFIG_DIR": "/srv/tidy/.claude-b"}}
	if changed, err := list.Hand(ctx, moved); err != nil || !changed {
		t.Errorf("handing tidy with another environment did not change the list: %v, %v", changed, err)
	}
	if took, err := list.Take(ctx, "acme"); err != nil || !took {
		t.Errorf("Take(acme) = %v, %v", took, err)
	}
	if took, err := list.Take(ctx, "acme"); err != nil || took {
		t.Errorf("Take(acme) again = %v, %v", took, err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	again, err := OpenMachineWriter(ctx, d)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = again.Close() })
	if got, err := again.FleetList().Read(ctx); err != nil || !slices.EqualFunc(got, []spec.Fleet{moved}, spec.Fleet.Same) {
		t.Errorf("Read after Take and a new open = %v, %v", got, err)
	}
}
