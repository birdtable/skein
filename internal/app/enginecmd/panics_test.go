package enginecmd

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/step"
)

// Rounds that panic in a step end the step, and the panic is how it ended:
// Work returns, with nothing left waiting on the rounds.
//
// What it costs when this fails: one fleet's panic ends the Engine, and
// every fleet's rounds with it.
func TestAPanicInTheRoundsEndsTheStepAlone(t *testing.T) {
	t.Parallel()
	returned := make(chan struct{})
	err := step.Run(t.Context(), step.Limits{Grace: time.Minute}, func(ctx context.Context) error {
		defer close(returned)
		Work(ctx, func(asking context.Context, keeps func(bool)) {
			keeps(true)
			<-asking.Done()
		}, func(context.Context) int { panic("boom") })
		return nil
	})
	var p *step.Panic
	if !errors.As(err, &p) || p.Value != "boom" {
		t.Errorf("the step ended with %v, want the rounds' panic", err)
	}
	select {
	case <-returned:
	default:
		t.Error("Work was left behind, waiting on rounds that panicked")
	}
}
