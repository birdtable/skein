package ledger

import (
	"context"
	"errors"
	"testing"

	"github.com/birdtable/skein/internal/kernel/step"
)

// A panic in a replay ends neither the process nor the replay's waiters, and
// panics again in the next Feed, in the step of the round that asks.
//
// What it costs when this fails: one fleet's bad ledger line ends the Engine
// and every fleet in it, or is lost and nothing says it (#5003).
func TestAReplaysPanicEndsTheNextFeedsStepAlone(t *testing.T) {
	t.Parallel()
	x := &Index{agents: map[string]*folds{}, planted: func() { panic("a planted fault") }}
	lines := chainOf(50, 1, "a")
	if x.Feed(lines) {
		t.Fatal("the index answers before its first replay")
	}
	<-x.Replayed()
	err := step.Run(t.Context(), step.Limits{}, func(context.Context) error {
		x.Feed(lines) //nolint:contextcheck // Feed takes no context
		return nil
	})
	p, ok := errors.AsType[*step.Panic](err)
	if !ok {
		t.Fatalf("the next feed's step ended %v, want the replay's panic", err)
	}
	if first, ok := p.Value.(*step.Panic); !ok || first.Value != "a planted fault" {
		t.Errorf("the panic is %v, want the planted one", p.Value)
	}
	// the index is not left replaying: the next feed starts another
	if x.Feed(lines) {
		t.Fatal("the index answers for a chain it never replayed")
	}
	<-x.Replayed()
}
