//go:build cgo

package main

// The Engine's process over the program's own databases, killed and run again.
// It runs no worker, so only the restore at its start can own a listed fleet
// again: no reading of the list follows.

import (
	"context"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/adapters/engineclient"
	"github.com/birdtable/skein/internal/engine/host/door"
	"github.com/birdtable/skein/internal/engine/host/process"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// runEngine runs an Engine on state, its socket in a folder there, until
// ctx ends, and returns once it listens: a client of its door, and where
// Run's end comes.
func runEngine(ctx context.Context, t *testing.T, state string, say func(string, ...any)) (engineclient.Client, <-chan error) {
	t.Helper()
	listening, ended := make(chan string, 1), make(chan error, 1)
	c := process.Config{
		Folder:    door.Dir(state),
		Lock:      filepath.Join(state, "engine.lock"),
		Databases: databases{dirs: paths.Dirs{Home: state, State: state, Config: state}},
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

// engineOwns is the first argument of ownAndWait's child, and the line it
// prints where it is to be killed.
const engineOwns = "engine-owns"

// ownAndWait is the engineOwns child: an Engine on state owns the fleets
// acme, shop, tidy and web, lets shop go, then the child prints engineOwns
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
	fmt.Println(engineOwns) //nolint:forbidigo // the child's own output, which the parent kills it at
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
	killed, cancel := context.WithTimeout(t.Context(), testkit.Scale(t, time.Minute, 5, 0)) // 0: stretched for race alone
	defer cancel()
	if out, err := testkit.RerunKillAt(killed, 1<<20, engineOwns, engineOwns, state); err != nil {
		t.Fatalf("the engine that owns the fleets: %v\n%s", err, out)
	}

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
