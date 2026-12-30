//go:build cgo

package main

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/adapters/dirs"
	"github.com/birdtable/skein/internal/database/store"
	"github.com/birdtable/skein/internal/facts/event"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// The program leaves one run of each start in the machine's database: its
// login unit's variable makes it the service's, and a signal is why it
// stopped.
//
// What it costs when this fails: every start reads as run by hand, or no
// run is kept at all.
func TestTheProgramKeepsItsRun(t *testing.T) {
	t.Parallel()
	home := testkit.ShortDir(t)
	env := placed(map[string]string{"HOME": home, "XDG_STATE_HOME": filepath.Join(home, "s"), "XDG_RUNTIME_DIR": filepath.Join(home, "r"), spec.EngineServiceEnv: "1"})
	getenv := func(k string) string { return env[k] }
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	said := &syncBuffer{wrote: make(chan struct{}, 1)}
	done := make(chan int, 1)
	go func() { done <- run(ctx, nil, getenv, said, noLoop) }()
	if !listens(t, said, done) {
		return
	}
	cancel()
	if code := <-done; code != 0 {
		t.Fatalf("the stop: %d %q", code, said.String())
	}
	d, err := dirs.ReadHere(getenv)
	if err != nil {
		t.Fatal(err)
	}
	w, err := store.OpenMachineWriter(t.Context(), d)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := w.Close(); err != nil {
			t.Error(err)
		}
	}()
	got, err := w.RunsOfEngine(t.Context(), event.LocalMachine())
	if err != nil || len(got) != 1 {
		t.Fatalf("the runs kept: %+v (%v), want one", got, err)
	}
	if r := got[0]; r.StartedBy != spec.EngineStartedByService || r.StopReason != spec.EngineStopSignal || r.StoppedAt.Before(r.StartedAt) {
		t.Errorf("the run kept: %+v, want one the service started and a signal stopped", r)
	}
}
