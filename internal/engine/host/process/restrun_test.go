package process

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// An engine nothing needs ends its own run after the grace, naming why, and
// each owned fleet's ledger says so. An open command, a job of its own, a
// source that can't be read and a run its login unit started each keep it
// up.
//
// What it costs when this fails: the engine runs for good with no agent, or
// stops under a backup, or a stop of its own reads as a fall.
func TestAnEngineNothingNeedsEndsItsOwnRun(t *testing.T) {
	t.Parallel()
	const grace = 50 * time.Millisecond
	at := time.Date(2026, 12, 22, 8, 0, 0, 0, time.UTC)
	none := func() (string, time.Time) { return "", time.Time{} }
	for _, tc := range []struct {
		name  string
		asked func() (string, time.Time)
		door  func(*fakeGate, *needDB)
		set   func(*Config, *Fleets)
		why   string // what keeps it up, "" where it rests
		again bool   // a hold refused starts the grace again, so it stays up with no reason left to name
		never bool   // it never asks at all
	}{
		{name: "nothing needs it"},
		{name: "a command is open", asked: func() (string, time.Time) { return "skein status", time.Time{} }, why: "skein status is connected"},
		{name: "a call comes as it ends", door: func(g *fakeGate, _ *needDB) { g.busy = true }, again: true},
		{name: "a start is queued as it ends", door: func(g *fakeGate, db *needDB) {
			g.held = func() {
				db.queued = []spec.Queued{{Agent: "hub", Action: spec.QueueStart, State: spec.QueueWaiting}}
			}
		}, why: "acme's hub waits to start"},
		{name: "a backup runs", set: func(_ *Config, f *Fleets) { f.copying.RLock() }, why: "a backup or an export runs"},
		{name: "a sweep runs", set: func(_ *Config, f *Fleets) { f.tidying.Store(true) }, why: "a database is swept"},
		{name: "events wait", set: func(c *Config, _ *Fleets) {
			c.Waiting = func() (int, time.Time, error) { return 2, at, nil }
		}, why: "2 events wait to be stored"},
		{name: "a job runs", set: func(c *Config, _ *Fleets) { c.Jobs = func() (string, error) { return "check", nil } }, why: "a check job runs"},
		{name: "the jobs are unread", set: func(c *Config, _ *Fleets) { c.Jobs = func() (string, error) { return "", errors.New("away") } },
			why: "what needs the Engine could not be read: the jobs that run: away"},
		{name: "its login unit started it", set: func(c *Config, _ *Fleets) { c.StartedBy = spec.EngineStartedByService }, never: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dbs := &chains{opened: &opened{}, lines: map[string][]ledger.Line{}}
			f := NewFleets(time.Now)
			f.host = "box"
			db := &needDB{}
			f.dbs["acme"] = restDB{needDB: db, chain: chainDB{all: dbs, name: "acme"}}
			f.owned["acme"] = spec.EngineFleet{Name: "acme"}
			var looks atomic.Int64
			looked := make(chan struct{})
			c := Config{Machine: "box", Rested: ledger.RestedLine, RestAfter: func() time.Duration {
				if looks.Add(1) == 4*restAsks { // four graces have passed
					close(looked)
				}
				return grace
			}}
			if tc.set != nil {
				tc.set(&c, f)
			}
			asked := tc.asked
			if asked == nil {
				asked = none
			}
			g := &fakeGate{asked: asked}
			if tc.door != nil {
				tc.door(g, db)
			}
			ctx, stop := context.WithCancel(t.Context())
			run, end := context.WithCancelCause(ctx)
			var wg sync.WaitGroup
			wg.Go(func() { f.restsWhenUnneeded(run, c, time.Now, g, end) })
			if tc.why == "" && !tc.never && !tc.again {
				wg.Wait() // it ends by itself, or the package's timeout names this test
				stop()
				if !g.gone {
					t.Error("the calls that came as it ended were let in")
				}
				got := dbs.lines["acme"]
				if !errors.Is(context.Cause(run), spec.ErrEngineRested) || len(got) != 1 || got[0].Action != ledger.Rested || got[0].By != "engine" {
					t.Errorf("ended for %v with %+v in its ledger, want ErrEngineRested and one rested line", context.Cause(run), got)
				}
				return
			}
			if tc.never {
				wg.Wait() // it returns without a look
			} else {
				select {
				case <-looked:
				case <-run.Done():
				}
			}
			ended := run.Err()
			stop()
			wg.Wait()
			got := f.need.Load()
			if ended != nil || len(dbs.lines["acme"]) != 0 || tc.never != (got == nil) || got != nil && !tc.again && got.why != tc.why {
				t.Errorf("ended %v, %+v in its ledger, needed for %+v; want it up for %q", ended, dbs.lines["acme"], got, tc.why)
			}
		})
	}
}

// fakeGate is a door no call is open at: busy refuses each hold, and held
// is what a command did just before one.
type fakeGate struct {
	asked      func() (string, time.Time)
	busy, gone bool
	held       func()
}

func (g *fakeGate) Asked() (string, time.Time) { return g.asked() }
func (g *fakeGate) LetIn(gone bool)            { g.gone = gone }
func (g *fakeGate) Hold() bool {
	if g.held != nil {
		g.held()
	}
	return !g.busy
}

// restDB is a fleet's database that keeps what can need the engine and the
// ledger lines appended.
type restDB struct {
	*needDB
	chain chainDB
}

func (d restDB) Head(ctx context.Context, m string) (spec.Head, error) { return d.chain.Head(ctx, m) }
func (d restDB) Append(ctx context.Context, b []byte) (spec.Head, error) {
	return d.chain.Append(ctx, b)
}
