package hook

import (
	"context"
	"testing"

	"github.com/birdtable/skein/internal/app/hooks"
	state "github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/facts/unsent"
	"github.com/birdtable/skein/internal/kernel/reasons"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// A turn that ends while the Engine gives no answer is kept, and once an
// Engine takes it in the session reads idle, not working from the turn's start
// before it. A session's turns that end meanwhile are kept in one file.
//
// What it costs when this fails: after an install swaps the Engine, an agent
// at its prompt shows as working until its next prompt, or each stop with no
// Engine leaves one more file.
func TestATurnThatEndsWithNoEngineReadsIdleOnceTakenIn(t *testing.T) { //nolint:paralleltest // serial: newFixture sets the state folders with t.Setenv
	for name, c := range map[string]struct {
		event, payload string
		err            error
	}{
		"stopped":           {EvStop, `{"session_id":"s1"}`, spec.ErrEngineDown},
		"restarting":        {EvStop, `{"session_id":"s1"}`, spec.ErrEngineRestarting},
		"slow":              {EvStop, `{"session_id":"s1"}`, spec.ErrEngineSlow},
		"given up":          {EvStop, `{"session_id":"s1"}`, context.DeadlineExceeded},
		"another release":   {EvStop, `{"session_id":"s1"}`, doorMismatched(reasons.DoorMismatch("2", "1"))},
		"a failed turn too": {EvStopFailure, `{"session_id":"s1","error":"server_error"}`, spec.ErrEngineDown},
	} {
		x := newFixture(t, "builder-2", "building")
		x.d.Record, x.d.RecordEnd = hooks.KeepUnsent, hooks.KeepTurnEnd
		x.d.Engine = &asked{err: c.err}
		if code := x.run(c.event, "", c.payload); code != 0 || x.out.Len()+x.err.Len() != 0 {
			t.Errorf("%s: %d, %q, %q, want the stop to pass in silence", name, code, x.out.String(), x.err.String())
		}
		x.run(c.event, "", c.payload) // the next turn's end writes it over
		if n, _, err := unsent.Waiting(x.d.Dirs.State); n != 1 || err != nil {
			t.Errorf("%s: %d files kept after two stops (%v), want 1", name, n, err)
		}
		// the Engine starts: it takes in what was kept, over the turn's start
		// it already held
		last := &state.HookReading{Session: "s1", Kind: state.HookTurnStart}
		if err := unsent.TakeInProject(x.d.Dirs.State, "acme", func(e spec.SpoolEvent, _ []byte) error {
			last.Kind, last.Turn, last.TurnAt, last.At = e.Kind, e.Kind, e.TS, e.TS
			return nil
		}); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if d, ok := state.HookSays(last, spec.Yes); !ok || d.State != state.Idle {
			t.Errorf("%s: the session reads %q from its %s, want idle", name, d.State, last.Kind)
		}
		if n, _, err := unsent.Waiting(x.d.Dirs.State); n != 0 || err != nil {
			t.Errorf("%s: %d files left once taken in (%v), want none", name, n, err)
		}
	}
}
