//go:build cgo

package main

import (
	"testing"
	"time"

	"github.com/birdtable/skein/internal/adapters/engineclient"
	"github.com/birdtable/skein/internal/facts/registry"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// Once the Engine opens the machine's database, its own lookups in the
// registry of projects under its state folder read the database's writer
// in process: a project the writer holds is found with no socket recorded
// and no door to ask. Another state folder's registry is the one the build
// wired, and once the Engine lets its own go, its state folder's is too.
//
// What it costs when this fails: every hook call the Engine answers reads
// its socket record from a file, makes a request to its own door and runs a
// statement, to find the roster of a fleet whose registry no write moved;
// or a fleet's question about another state folder reads the Engine's own
// registry, and is refused for a roster that is not in it.
func TestTheEnginesLookupsReadTheRegistryInProcess(t *testing.T) { //nolint:paralleltest // serial: it wires the build's registry, which a test beside it reads
	t.Cleanup(spec.RegisterProjectRows(func(state string) spec.ProjectRows { return engineclient.AtSocket(state) }))
	root := isolate.TempDir(t)
	d := paths.Dirs{Home: root, State: root, Config: root}
	held := databases{dirs: d}
	m, err := held.Machine(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = m.Close() })
	t.Cleanup(func() { spec.LetGoProjectRows(root) })
	acme := spec.ProjectEntry{Name: "acme", File: "/box/acme/skein.toml", Registered: time.Date(2026, 12, 9, 5, 0, 0, 0, time.UTC)}
	if err := m.PutProject(t.Context(), acme); err != nil {
		t.Fatal(err)
	}
	e, ok, err := registry.Lookup(d, "acme")
	if err != nil || !ok || e.File != acme.File {
		t.Errorf("the Engine's lookup of acme, with no socket recorded: %+v, %v, %v; want its roster from the writer", e, ok, err)
	}
	other := paths.Dirs{Home: root, State: isolate.TempDir(t), Config: root}
	if e, ok, err := registry.Lookup(other, "acme"); ok {
		t.Errorf("a lookup under another state folder, whose Engine is not up: %+v, %v, %v; want the door's answer, never this Engine's registry", e, ok, err)
	}
	spec.LetGoProjectRows(root)
	if e, ok, err := registry.Lookup(d, "acme"); ok {
		t.Errorf("a lookup once the Engine let its registry go, with no socket recorded: %+v, %v, %v; want the door's answer, not the writer's", e, ok, err)
	}
}
