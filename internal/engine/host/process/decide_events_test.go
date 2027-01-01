package process

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/engine/host/door"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// The events recorded in answering a guard's question go in with its
// decision, one write for the call to wait on. Where that write fails, comes
// too late or never begins, each is kept unsent, once; where the database
// refuses an event, the decision goes in without it and the call has its
// answer.
//
// What it costs when this fails: each guarded call waits for two commits in
// a row, or a call that was refused, or one whose event could not be a row,
// is missing from the history.
func TestAGuardsEventsGoInWithItsDecision(t *testing.T) {
	t.Parallel()
	away, unread := errors.New("nothing listens"), errors.New("the roster can't be read")
	for name, c := range map[string]struct {
		db         decided
		decides    error
		left       time.Duration
		rows       []string // the outcomes stored
		with, kept []string
		err        error
	}{
		"both are written":       {left: time.Hour, rows: []string{spec.DecisionAllow}, with: []string{"q1.pre", "q1.guard"}},
		"the write fails":        {left: time.Hour, db: decided{err: away}, kept: []string{"q1.pre", "q1.guard"}, err: away},
		"an event is refused":    {left: time.Hour, db: decided{refuses: true}, rows: []string{spec.DecisionAllow}, kept: []string{"q1.pre", "q1.guard"}},
		"the guard gives none":   {left: time.Hour, decides: unread, kept: []string{"q1.pre", "q1.guard"}, err: unread},
		"no time is left for it": {left: time.Second, rows: []string{spec.DecisionDeny}, with: []string{"q1.pre", "q1.guard"}, err: errTooLate},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			db := c.db
			db.o, db.name = &opened{}, "acme"
			fl := NewFleets(time.Now)
			fl.open = func(string) (FleetDatabase, error) { return &db, nil }
			fl.has = func(string) (bool, error) { return true, nil }
			var kept []string
			fl.keepUnsent = func(p spec.EventPut) error { kept = append(kept, p.Event.ID); return nil }
			fl.decide = func(ctx context.Context, ask spec.HookAsk, _ spec.Fleet, put PutEvent, _ spec.BindingRows) (spec.HookAnswer, error) {
				for _, what := range []string{".pre", ".guard"} {
					if err := put(ctx, spec.SpoolEvent{ID: ask.ID + what}, nil); err != nil {
						t.Errorf("%s was not taken: %v", what, err)
					}
				}
				return spec.HookAnswer{Contract: spec.DoorVersion, Decision: spec.HookAllow}, c.decides
			}
			a, err := fl.Decide(door.WithAsker(t.Context(), "a hook"), spec.HookAsk{ID: "q1", Event: "PreToolUse", Guard: "gate",
				Caller: spec.HookCaller{Project: "acme"}, By: time.Now().Add(c.left)})
			if !errors.Is(err, c.err) || err == nil && a.Decision != spec.HookAllow {
				t.Errorf("the call: %+v, %v, want the error %v", a, err, c.err)
			}
			var rows []string
			for _, r := range db.rows {
				rows = append(rows, r.Outcome)
			}
			if !slices.Equal(rows, c.rows) || !slices.Equal(db.with, c.with) || !slices.Equal(kept, c.kept) || len(db.events) != 0 {
				t.Errorf("stored %q with the events %q, kept %q and put %q alone; want %q, %q, %q and none", rows, db.with, kept, db.events, c.rows, c.with, c.kept)
			}
		})
	}
}
