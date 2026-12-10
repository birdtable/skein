package engine

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

type looks struct {
	run  spec.EngineOwnRun
	ks   []spec.Keeping
	err  error
	kerr error
}

func (l looks) OwnRun(context.Context) (spec.EngineOwnRun, error) { return l.run, l.err }
func (l looks) Keeping(context.Context) ([]spec.Keeping, error)   { return l.ks, l.kerr }

// Look says a kept fleet by its last round's age, a held one by when and why
// it stopped, and a read that failed as unread, never as no fleets.
//
// What it costs when this fails: a person reads a stopped fleet as kept, or
// a fleet list that could not be read as empty.
func TestLook(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 10, 13, 5, 0, 0, time.Local)
	clock := func() time.Time { return now }
	last := now.Add(-3 * time.Minute)
	l := looks{run: spec.EngineOwnRun{StartedAt: time.Date(2026, 12, 10, 13, 2, 0, 0, time.Local)}, ks: []spec.Keeping{
		{Fleet: "acme", State: spec.KeepingKept, LastRound: &last},
		{Fleet: "ops", State: spec.KeepingHeld, Since: now, Ends: 5},
	}}
	got, err := Look(t.Context(), l, clock)
	if err != nil {
		t.Fatal(err)
	}
	said := strings.Join(got.Lines(), "\n")
	for _, w := range []string{"since 13:02", "acme     last round 3 min ago", "ops      stopped keeping at 13:05, after it ended 5 times"} {
		if !strings.Contains(said, w) {
			t.Errorf("missing %q:\n%s", w, said)
		}
	}
	if got.Fleets[0].LastRoundS == nil || *got.Fleets[0].LastRoundS != 180 || got.Fleets[1].LastRoundS != nil || got.Fleets[1].Kept {
		t.Errorf("json rows %+v", got.Fleets)
	}
	l.kerr = errors.New("no answer in 1 s")
	if got, _ = Look(t.Context(), l, clock); !strings.Contains(strings.Join(got.Lines(), "\n"), "unread: no answer in 1 s") || len(got.Unread) != 1 {
		t.Errorf("a failed read was not said unread: %+v", got.Unread)
	}
	if _, err := Look(t.Context(), looks{err: spec.ErrEngineDown}, clock); !IsDown(err) {
		t.Errorf("down read as %v", err)
	}
}
