package process

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/engine/host/door"
	"github.com/birdtable/skein/internal/facts/unsent"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// takingDB is a fleet's database that hands on each event put in it.
type takingDB struct {
	fleetDB
	put chan spec.SpoolEvent
}

func (d takingDB) PutEvent(_ context.Context, e spec.SpoolEvent, _ []byte) error {
	d.put <- e
	return nil
}

type taking struct {
	*opened
	put chan spec.SpoolEvent
}

func (o taking) Fleet(ctx context.Context, name string) (FleetDatabase, error) {
	db, err := o.opened.Fleet(ctx, name)
	if err != nil {
		return nil, err
	}
	return takingDB{fleetDB: db.(fleetDB), put: o.put}, nil
}

// The running engine takes an unsent event into its fleet's database, a
// fleet it does not own too, and removes the file.
//
// What it costs when this fails: a dropped row stays dropped, and its
// session's rows are never read again.
func TestTheEngineTakesInAnUnsentEvent(t *testing.T) {
	t.Parallel()
	state := isolate.TempDir(t)
	if _, err := unsent.Hold(state, spec.SpoolEvent{ID: "e1", Project: "acme", Session: "s1", Kind: "turn.start"}); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	dbs := taking{opened: &opened{}, put: make(chan spec.SpoolEvent, 1)}
	done := make(chan error, 1)
	folder := filepath.Join(testkit.ShortDir(t), door.Folder)
	takeIn := func(put func(spec.SpoolEvent) error) error { return unsent.TakeIn(state, put) }
	go func() { done <- Run(ctx, Config{Folder: folder, Databases: dbs, TakeIn: takeIn}) }()
	select {
	case e := <-dbs.put:
		if e.ID != "e1" || e.Session != "s1" {
			t.Errorf("took in %+v", e)
		}
	case err := <-done:
		t.Fatalf("the engine ended: %v", err)
	case <-time.After(10 * time.Second):
		t.Fatal("nothing was taken in within 10 s")
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if left, err := unsent.Sessions(state, "acme"); err != nil || len(left) != 0 {
		t.Errorf("left %v, %v", left, err)
	}
}
