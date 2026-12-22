package process

import (
	"context"
	"errors"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/adapters/engineclient"
	"github.com/birdtable/skein/internal/engine/host/door"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// The call that asks why the Engine is up is never its own reason, though
// the rest asks while it is being answered, its grace long passed by then.
//
// What it costs when this fails: a person asks what keeps the Engine up and
// reads their own command, not what does.
func TestTheCallThatAsksWhyTheEngineIsUpIsNotItsOwnReason(t *testing.T) {
	t.Parallel()
	f := NewFleets(time.Now)
	db := &slowRuns{machineDB: &machineDB{}, entered: make(chan struct{}), release: make(chan struct{})}
	f.machine, f.host = db, "box"
	f.recordsRun(t.Context(), Config{Machine: "box"}, time.Now)
	state := testkit.ShortDir(t)
	d, err := door.Open(t.Context(), filepath.Join(state, door.Folder), f)
	if errors.Is(err, door.ErrNotHere) {
		t.Skip("this system has no Unix socket, and the door says so") //nolint:forbidigo // tests.admission.5: Windows has no Unix socket; the refusal is what it gives
	}
	if err != nil {
		t.Fatal(err)
	}
	if err := door.Record(state, d.Addr()); err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithCancel(t.Context())
	run, end := context.WithCancelCause(ctx)
	var wg sync.WaitGroup
	defer wg.Wait()
	defer stop()
	wg.Go(func() { _ = d.Serve(ctx) })

	var got spec.EngineOwnRun
	answered := make(chan error, 1)
	wg.Go(func() {
		var err error
		got, err = engineclient.AtSocket(state).OwnRun(ctx)
		answered <- err
	})
	select {
	case <-db.entered:
	case err := <-answered:
		t.Fatalf("answered before it read the runs: %v", err)
	}

	// Rounds inside the window, until the grace has passed twice over.
	var looks atomic.Int64
	looked := make(chan struct{})
	c := Config{Machine: "box", RestAfter: func() time.Duration {
		if looks.Add(1) == 2*restAsks {
			close(looked)
		}
		return 50 * time.Millisecond
	}}
	rounds, halt := context.WithCancel(run)
	rested := make(chan struct{})
	wg.Go(func() { defer close(rested); f.restsWhenUnneeded(rounds, c, time.Now, d, end) })
	select {
	case <-looked:
	case <-rested:
		t.Fatal("it rested with the call open")
	}
	halt()
	<-rested
	close(db.release)
	if err := <-answered; err != nil {
		t.Fatal(err)
	}
	if got.NeededBy != "" || got.RestsAt == nil {
		t.Errorf("needed by %q, stops at %v; want no reason and a time", got.NeededBy, got.RestsAt)
	}
}

// slowRuns is a machine's database whose read of the Engine's runs says it
// began and waits to be let go.
type slowRuns struct {
	*machineDB
	entered, release chan struct{}
}

func (s *slowRuns) RunsOfEngine(ctx context.Context, m string) ([]spec.EngineRun, error) {
	close(s.entered)
	<-s.release
	return s.machineDB.RunsOfEngine(ctx, m)
}
