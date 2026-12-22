package hookask

import (
	"context"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// restarting is an Engine that is restarting at the first ask and answers
// the next, keeping when each ask was to give up.
type restarting struct {
	spec.EngineHook
	by []time.Time
}

func (r *restarting) AskHook(_ context.Context, ask spec.HookAsk) (spec.HookAnswer, error) {
	r.by = append(r.by, ask.By)
	if len(r.by) == 1 {
		return spec.HookAnswer{}, spec.ErrEngineRestarting
	}
	return spec.HookAnswer{}, nil
}

// The wait for a restarting Engine takes nothing from the time the entry
// gives its answer: a guard asked again may take until the entry's own end,
// and the plain entry has its own window from the moment it asks again.
//
// What it costs when this fails: an Engine that comes back late in the wait
// is given what is left of it, and the tool call is refused as slow though
// the Engine is up and the entry has most of its time left.
func TestARestartsWaitLeavesTheAnswerItsOwnTime(t *testing.T) {
	t.Parallel()
	// An hour and a minute apart, so no machine's speed moves the outcome.
	w := Waits{Plain: time.Minute, Restart: 10 * time.Minute, Poll: time.Millisecond}
	ctx, cancel := context.WithTimeout(t.Context(), time.Hour)
	defer cancel()
	end, _ := ctx.Deadline()
	for _, guard := range []string{"gate", ""} {
		engine := &restarting{}
		asked := Ask(ctx, engine, Question{Event: EvPreToolUse, Guard: guard}, w)
		if asked.Err != nil || len(engine.by) != 2 {
			t.Fatalf("guard %q: %d asks, %v", guard, len(engine.by), asked.Err)
		}
		if guard == "" {
			if left := time.Until(engine.by[1]); left > w.Plain {
				t.Errorf("the plain entry: asked again for %s, want at most %s", left, w.Plain)
			}
		} else if !engine.by[1].Equal(end) {
			t.Errorf("guard %q: asked again until %s before the entry's end, want the end", guard, end.Sub(engine.by[1]))
		}
	}
}
