//go:build cgo

package store

// The Engine's process over this package's databases, killed and run again.
// It runs no worker, so only the restore at its start can own a listed fleet
// again: no reading of the list follows.

import (
	"context"
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"testing"

	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/adapters/engineclient"
	"github.com/birdtable/skein/internal/engine/host/door"
	"github.com/birdtable/skein/internal/engine/host/process"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// stateDatabases are the Engine's databases in one state folder.
type stateDatabases struct{ dirs paths.Dirs }

func (b stateDatabases) Machine(ctx context.Context) (process.MachineDatabase, error) {
	return OpenMachineWriter(ctx, b.dirs)
}

func (b stateDatabases) Fleet(ctx context.Context, name string) (process.FleetDatabase, error) {
	return OpenFleetWriter(ctx, b.dirs, name)
}

func (b stateDatabases) Has(name string) (bool, error) {
	p, err := b.dirs.FleetDatabase(name)
	if err != nil {
		return false, err
	}
	_, err = os.Stat(p)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	return err == nil, err
}

// runEngine runs an Engine on state, its socket in a folder there, until
// ctx ends, and returns once it listens: a client of its door, and where
// Run's end comes.
func runEngine(ctx context.Context, t *testing.T, state string, say func(string, ...any)) (engineclient.Client, <-chan error) {
	t.Helper()
	listening, ended := make(chan string, 1), make(chan error, 1)
	c := process.Config{
		Folder:    door.Dir(state),
		Lock:      filepath.Join(state, "engine.lock"),
		Databases: stateDatabases{paths.Dirs{State: state}},
		Listening: func(addr string) { listening <- addr },
		Say:       say,
	}
	go func() { ended <- process.Run(ctx, c) }()
	select {
	case addr := <-listening:
		return engineclient.New(addr, engineclient.Dial{}), ended
	case err := <-ended:
		t.Fatalf("the engine ended before it listened: %v", err)
		return engineclient.Client{}, nil
	}
}

// rosterOf is the roster of the fleet name in state.
func rosterOf(state, name string) string { return filepath.Join(state, name+".toml") }

// ownAndWait is the engine-owns child: an Engine on state owns the fleets
// acme, shop, tidy and web, lets shop go, then the child prints killMarker
// and waits to be killed.
func ownAndWait(t *testing.T, state string) {
	t.Helper()
	client, _ := runEngine(t.Context(), t, state, nil)
	for _, name := range []string{"acme", "shop", "tidy", "web"} {
		if err := os.WriteFile(rosterOf(state, name), []byte("[project]\nname = \""+name+"\"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := client.Own(t.Context(), spec.Fleet{Name: name, File: rosterOf(state, name)}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := client.LetGo(t.Context(), "shop"); err != nil {
		t.Fatal(err)
	}
	killHere(t, "engine-owns")
	<-t.Context().Done()
}

// An Engine killed while it owns several fleets leaves them all to the next
// one, which owns each again at its start, from its own roster; one let go
// before the kill stays let go.
//
// What it costs when this fails: after a crash the restarted Engine runs no
// worker for a fleet until a person hands it over again.
func TestARestartedEngineOwnsEveryFleetAKilledOneOwned(t *testing.T) {
	t.Parallel()
	state := testkit.ShortDir(t)
	killAt(t, "engine-owns", state)

	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	client, ended := runEngine(ctx, t, state, t.Logf)
	got, err := client.Fleets(ctx)
	stop()
	if eerr := <-ended; eerr != nil {
		t.Errorf("the restarted engine's stop: %v", eerr)
	}
	owned := map[string]string{}
	for _, f := range got.Fleets {
		owned[f.Name] = f.File
	}
	want := map[string]string{"acme": rosterOf(state, "acme"), "tidy": rosterOf(state, "tidy"), "web": rosterOf(state, "web")}
	if err != nil || len(got.Fleets) != len(want) || !maps.Equal(owned, want) {
		t.Errorf("the restarted engine owns %+v (%v), want %v", got.Fleets, err, want)
	}
}
