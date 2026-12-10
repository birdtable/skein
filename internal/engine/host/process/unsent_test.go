package process

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/engine/host/door"
	"github.com/birdtable/skein/internal/facts/unsent"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// put is one event put in a fleet's database, with its content.
type put struct {
	e       spec.SpoolEvent
	content []byte
}

// takingDB is a fleet's database that hands on each event put in it.
type takingDB struct {
	fleetDB
	put chan put
}

func (d takingDB) PutEvent(_ context.Context, e spec.SpoolEvent, content []byte) error {
	d.put <- put{e, content}
	return nil
}

type taking struct {
	*opened
	put chan put
}

func (o taking) Fleet(ctx context.Context, name string) (FleetDatabase, error) {
	db, err := o.opened.Fleet(ctx, name)
	if err != nil {
		return nil, err
	}
	return takingDB{fleetDB: db.(fleetDB), put: o.put}, nil
}

// The running engine takes a turn start whose send failed into its fleet's
// database, a fleet it does not own too, its data too large for a row as
// content, and removes the file.
//
// What it costs when this fails: a dropped row stays dropped, and its
// session's rows are never read again.
func TestTheEngineTakesInAnUnsentEvent(t *testing.T) {
	t.Parallel()
	state := isolate.TempDir(t)
	big := strings.Repeat("x", unsent.MaxFields+1)
	held := unsent.Filled(spec.SpoolEvent{Project: "acme", Session: "s1", Kind: "turn.start", Src: "hook", Data: map[string]any{"prompt": big}})
	if _, err := unsent.Hold(state, held); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	dbs := taking{opened: &opened{}, put: make(chan put, 1)}
	done := make(chan error, 1)
	folder := filepath.Join(testkit.ShortDir(t), door.Folder)
	takeIn := func(put func(spec.SpoolEvent, []byte) error) error { return unsent.TakeIn(state, put) }
	go func() { done <- Run(ctx, Config{Folder: folder, Databases: dbs, TakeIn: takeIn}) }()
	select {
	case p := <-dbs.put:
		if p.e.ID != held.ID || p.e.Session != "s1" || p.e.Data != nil || p.e.DataBytes != len(p.content) || !strings.Contains(string(p.content), big) {
			t.Errorf("took in %+v with %d bytes, want %s with its data as content", p.e, len(p.content), held.ID)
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

// A delay in taking events in is said as a delay: how many wait, how old the
// oldest is, that none is lost, and a line once they are taken in. The same
// cause is said once.
//
// What it costs when this fails: a log that says "could not be taken in" for
// a wait of seconds reads as lost events, and a person restarts a healthy
// Engine.
func TestADelayInTakingInIsSaidAsADelayWithNothingLost(t *testing.T) {
	t.Parallel()
	var said []string
	failing := true
	c := Config{
		Say: func(format string, a ...any) { said = append(said, fmt.Sprintf(format, a...)) },
		TakeIn: func(func(spec.SpoolEvent, []byte) error) error {
			if failing {
				return context.DeadlineExceeded
			}
			return nil
		},
		Waiting: func() (int, time.Time, error) { return 3, time.Now().Add(-42 * time.Second), nil },
	}
	var r takeRound
	for range 3 {
		r.run(t.Context(), c, &Fleets{})
	}
	failing = false
	r.run(t.Context(), c, &Fleets{})
	r.run(t.Context(), c, &Fleets{})
	if len(said) != 2 {
		t.Fatalf("said %d lines, want the delay once and the catch-up once: %q", len(said), said)
	}
	for _, want := range []string{"3 on disk", "oldest kept 42s ago", "none is lost", "every 2s", "context deadline exceeded"} {
		if !strings.Contains(said[0], want) {
			t.Errorf("the delay line %q lacks %q", said[0], want)
		}
	}
	if !strings.Contains(said[1], "are taken in") {
		t.Errorf("the catch-up line is %q", said[1])
	}
}
