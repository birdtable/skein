package process_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/adapters/databaseclient"
	"github.com/birdtable/skein/internal/database/process"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// following hands on what c's stream says until t ends.
func following(t *testing.T, c *databaseclient.Program, projects ...string) (next func() spec.Moved) {
	t.Helper()
	ctx, stop := context.WithCancel(t.Context())
	heard, ended := make(chan spec.Moved, 100), make(chan error, 1)
	go func() {
		ended <- c.EachMove(ctx, func() []string { return projects }, func(m spec.Moved) { heard <- m })
	}()
	t.Cleanup(func() {
		stop()
		if err := <-ended; !errors.Is(err, context.Canceled) {
			t.Errorf("the reader ended on %v, want its caller's end", err)
		}
	})
	return func() spec.Moved {
		t.Helper()
		select {
		case m := <-heard:
			return m
		case <-time.After(hang):
			t.Fatal("nothing more was heard")
			return spec.Moved{}
		}
	}
}

// Every move of the stream reaches the one function that hears them: one of a
// table this side does not know, and a restore's word, which names no table.
//
// What it costs when this fails: a database is replaced and the Engine goes on
// with what it had read and queued of the one before.
func TestEveryMoveReachesTheOneFunction(t *testing.T) {
	t.Parallel()
	dbs := announcing{tells: make(chan func([]spec.Moved), 1)}
	o := serve(t, process.Config{Databases: dbs, Waiting: func() (int, error) { return 0, nil }, Rest: hang})
	next := following(t, o.Program, "", "acme")
	for _, project := range []string{"", "acme"} {
		if m := next(); m != (spec.Moved{Project: project}) {
			t.Fatalf("as the stream opens it hears %+v, want to read %q again", m, project)
		}
	}
	if err := o.Open(t.Context(), "fleet-acme"); err != nil {
		t.Fatal(err)
	}
	(<-dbs.tells)([]spec.Moved{{Table: "of_a_later_build"}, {What: spec.MovedReplaced}, {Table: spec.MovedEvents, Agent: "hub"}})
	var got []spec.Moved
	for range 3 {
		m := next()
		m.Cursor = spec.StreamCursor{}
		got = append(got, m)
	}
	want := []spec.Moved{
		{Project: "acme", Table: "of_a_later_build"},
		{Project: "acme", What: spec.MovedReplaced},
		{Project: "acme", Table: spec.MovedEvents, Agent: "hub"},
	}
	if !slices.Equal(got, want) {
		t.Errorf("it heard %+v, want %+v", got, want)
	}
}

// A reader whose program was started again is told to read each database again
// before any new move, though the new program has none of them open, and then
// hears the new one's.
//
// What it costs when this fails: a commit whose word was lost in the restart
// is never looked at, and nothing says so.
func TestAReaderReadsAgainAfterTheProgramWasStartedAgain(t *testing.T) {
	t.Parallel()
	first := announcing{tells: make(chan func([]spec.Moved), 1)}
	o := serve(t, process.Config{Databases: first, Waiting: func() (int, error) { return 0, nil }, Rest: hang})
	next := following(t, o.Program, "acme")
	next()
	if err := o.Open(t.Context(), "fleet-acme"); err != nil {
		t.Fatal(err)
	}
	(<-first.tells)([]spec.Moved{{Table: spec.MovedEvents}})
	was := next()
	o.stop()
	o.end(t)

	again := announcing{tells: make(chan func([]spec.Moved), 1)}
	o = serve(t, process.Config{State: o.config.State, Sockets: o.config.Sockets, Databases: again, Waiting: func() (int, error) { return 0, nil }, Rest: hang})
	if m := next(); m.Project != "acme" || m.Table != "" {
		t.Fatalf("after the restart it hears %+v first, want to read acme again", m)
	}
	if err := o.Open(t.Context(), "fleet-acme"); err != nil {
		t.Fatal(err)
	}
	(<-again.tells)([]spec.Moved{{Table: spec.MovedLedger}})
	if m := next(); m.Table != spec.MovedLedger || m.Cursor.Run == was.Cursor.Run {
		t.Errorf("of the new program it hears %+v, want its ledger's move", m)
	}
}
