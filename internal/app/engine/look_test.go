package engine

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/kernel/spec"
)

type looks struct {
	run  spec.EngineOwnRun
	ks   []spec.Keeping
	err  error
	kerr error
	jobs spec.EngineJobs
	jerr error
}

func (l looks) OwnRun(context.Context) (spec.EngineOwnRun, error) { return l.run, l.err }
func (l looks) Keeping(context.Context) ([]spec.Keeping, error)   { return l.ks, l.kerr }
func (l looks) Jobs(context.Context) (spec.EngineJobs, error)     { return l.jobs, l.jerr }

// Look says each fleet by its count line, one whose queue stopped by when and
// why, and a read that failed as unread, never as no fleets.
//
// What it costs when this fails: a person reads a stopped queue as running, or
// a fleet that could not be read as empty.
func TestLook(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 10, 13, 5, 0, 0, time.Local)
	clock := func() time.Time { return now }
	last := now.Add(-3 * time.Minute)
	used := now.Add(-45 * time.Second)
	l := looks{run: spec.EngineOwnRun{StartedAt: time.Date(2026, 12, 10, 13, 2, 0, 0, time.Local)}, ks: []spec.Keeping{
		{Fleet: "acme", State: spec.KeepingKept, LastRound: &last, LastUse: &used, UsedBy: "skein hook"},
		{Fleet: "ops", State: spec.KeepingHeld, Since: now, Ends: 5},
		{Fleet: "tidy", State: spec.KeepingHeld, Since: now, Ends: 1, Acting: true},
	}}
	n, wait, took := 2, 4*time.Second, 12*time.Millisecond
	since := now.Add(-time.Minute)
	l.jobs = spec.EngineJobs{Jobs: []spec.JobState{
		{Name: "writer", BusySince: &since, BusyWith: "a transaction", Waiting: &n, LongestWait: &wait, LastUnit: &took},
		{Name: "intake", Unread: "no answer"},
		{Name: "measures acme", LastAt: &since},
	}, Waiting: []spec.WaitingRow{{What: "starts for room", Count: 3, Since: since}}}
	got, err := Look(t.Context(), l, clock)
	if err != nil {
		t.Fatal(err)
	}
	got.Count(func(fleet string) (contract.Count, error) {
		if fleet == "acme" {
			return contract.Count{Running: 6, Queued: 10, Off: 11, Down: 1, NeedsYou: 2}, nil
		}
		return contract.Count{Queued: 1}, nil
	})
	said := strings.Join(got.Lines(), "\n")
	for _, w := range []string{"since 13:02", "Fleets", "acme     6 running (2 need you) · 10 queued · 11 off · 1 down", "ops      nothing running · 1 queued · its queue stopped at 13:05, after its worker ended 5 times (see engine.log); skein fleet start --apply --watch starts it again",
		"tidy     nothing running · 1 queued · its queue stopped at 13:05: something its last loop began still runs, and it starts again by itself once that ends",
		"writer         busy with a transaction since 13:04 · 2 waiting, the oldest 4 s · last took 12 ms", "intake         unread: no answer",
		"measures acme  idle · last at 13:04", "3 starts for room since 13:04", "p99 unread"} {
		if !strings.Contains(said, w) {
			t.Errorf("missing %q:\n%s", w, said)
		}
	}
	if got.Fleets[0].LastRoundS == nil || *got.Fleets[0].LastRoundS != 180 || got.Fleets[1].LastRoundS != nil || got.Fleets[0].LastUseS == nil || *got.Fleets[0].LastUseS != 45 || got.Fleets[0].UsedBy != "skein hook" || got.Fleets[1].LastUseS != nil || got.Fleets[0].Running == nil || *got.Fleets[0].Running != 6 || got.Fleets[1].Ends != 5 || got.Fleets[0].QueueStoppedAt != "" {
		t.Errorf("json rows %+v", got.Fleets)
	}
	if len(got.Jobs) != 3 || got.Jobs[0].LongestWaitS == nil || *got.Jobs[0].LongestWaitS != 4 || got.Jobs[1].Waiting != nil || got.HookP99 != nil || len(got.Waiting) != 1 {
		t.Errorf("json jobs %+v %+v", got.Jobs, got.Waiting)
	}
	got.Count(func(string) (contract.Count, error) { return contract.Count{}, errors.New("no roster") })
	if !strings.Contains(strings.Join(got.Lines(), "\n"), "acme     unread: no roster") {
		t.Errorf("a fleet not read was not said unread: %s", strings.Join(got.Lines(), "\n"))
	}
	l.jerr = errors.New("jobs gone")
	if got, _ = Look(t.Context(), l, clock); !strings.Contains(strings.Join(got.Lines(), "\n"), "unread: jobs gone") || len(got.Unread) != 1 {
		t.Errorf("a failed jobs read was not said unread: %+v", got.Unread)
	}
	l.jerr = nil
	l.kerr = errors.New("no answer in 1 s")
	if got, _ = Look(t.Context(), l, clock); !strings.Contains(strings.Join(got.Lines(), "\n"), "unread: no answer in 1 s") || len(got.Unread) != 1 {
		t.Errorf("a failed read was not said unread: %+v", got.Unread)
	}
	if _, err := Look(t.Context(), looks{err: spec.ErrEngineDown}, clock); !IsDown(err) {
		t.Errorf("down read as %v", err)
	}
}
