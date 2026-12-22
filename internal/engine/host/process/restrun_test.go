package process

import (
	"context"
	"errors"
	"sync"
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
		set   func(*Config, *Fleets)
		why   string // what keeps it up, "" where it rests
		never bool   // it never asks at all
	}{
		{name: "nothing needs it"},
		{name: "a command is open", asked: func() (string, time.Time) { return "skein status", time.Time{} }, why: "skein status is connected"},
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
			f.dbs["acme"] = restDB{needDB: &needDB{}, chain: chainDB{all: dbs, name: "acme"}}
			f.owned["acme"] = spec.EngineFleet{Name: "acme"}
			c := Config{Machine: "box", Rested: ledger.RestedLine, RestAfter: func() time.Duration { return grace }}
			if tc.set != nil {
				tc.set(&c, f)
			}
			asked := tc.asked
			if asked == nil {
				asked = none
			}
			ctx, stop := context.WithCancel(t.Context())
			run, end := context.WithCancelCause(ctx)
			var wg sync.WaitGroup
			wg.Go(func() { f.restsWhenUnneeded(run, c, time.Now, asked, end) })
			if tc.why == "" && !tc.never {
				wg.Wait() // it ends by itself, or the package's timeout names this test
				stop()
				got := dbs.lines["acme"]
				if !errors.Is(context.Cause(run), spec.ErrEngineRested) || len(got) != 1 || got[0].Action != ledger.Rested || got[0].By != "engine" {
					t.Errorf("ended for %v with %+v in its ledger, want ErrEngineRested and one rested line", context.Cause(run), got)
				}
				return
			}
			time.Sleep(4 * grace)
			ended := run.Err()
			stop()
			wg.Wait()
			got := f.need.Load()
			if ended != nil || len(dbs.lines["acme"]) != 0 || tc.never != (got == nil) || got != nil && got.why != tc.why {
				t.Errorf("ended %v, %+v in its ledger, needed for %+v; want it up for %q", ended, dbs.lines["acme"], got, tc.why)
			}
		})
	}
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
