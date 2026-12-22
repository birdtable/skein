package beside

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/step"
)

// A piece whose work panics ends, failed and saying so, and the next of its
// name starts.
//
// What it costs when this fails: the piece reads as running for good and is
// never started again, or its panic ends every fleet's loop.
func TestAPieceThatPanicsEndsAsFailed(t *testing.T) {
	t.Parallel()
	r := New(t.Context(), dirs(t), "acme", time.Now, nil)
	var again bool
	err := step.Run(t.Context(), step.Limits{Grace: time.Minute}, func(ctx context.Context) error {
		r.Start(ctx, "prune", time.Minute, func(context.Context) (string, error) { panic("planted") })
		r.Wait()
		again = r.Start(ctx, "prune", time.Minute, func(context.Context) (string, error) { return "", nil })
		r.Wait()
		return nil
	})
	if err == nil || !again {
		t.Errorf("the step ended with %v, and the next prune started: %v; want the panic and true", err, again)
	}
	r = New(t.Context(), dirs(t), "acme", time.Now, nil)
	_ = step.Run(t.Context(), step.Limits{Grace: time.Minute}, func(ctx context.Context) error {
		r.Start(ctx, "prune", time.Minute, func(context.Context) (string, error) { panic("planted") })
		r.Wait()
		return nil
	})
	if p := r.pieces["prune"]; p.Running() || !strings.Contains(p.Failed, "planted") {
		t.Errorf("the piece: %+v, want it ended and failed by the panic", p)
	}
}
