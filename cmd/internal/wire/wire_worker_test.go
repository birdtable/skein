package wire

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/step"
	"github.com/birdtable/skein/internal/plan"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// In a program that runs fleets' loops itself, a round past its limit ends
// the loop's step it is in, and the program runs on.
//
// What it costs when this fails: one fleet's hung round ends the Engine and
// every fleet with it, or is never given up on.
func TestAHungRoundEndsItsLoopWhereTheProgramRunsTheLoops(t *testing.T) { //nolint:paralleltest // serial: it sets the process's wiring
	was, watchdog := program, plan.RoundWatchdog
	t.Cleanup(func() { program, plan.RoundWatchdog = was, watchdog })
	program.Loops = true
	wireWorker()
	state := isolate.TempDir(t)
	err := step.Run(t.Context(), step.Limits{Grace: 10 * time.Second}, func(ctx context.Context) error {
		done := plan.Watchdog(ctx, state, "acme", time.Millisecond, "")("the floor timer")
		<-ctx.Done()
		done()
		return nil
	})
	if !errors.Is(err, step.ErrLeft) || !strings.Contains(err.Error(), "acme's round (the floor timer)") {
		t.Errorf("a round past its limit ended the loop with %v, want its step past its limit, naming the round", err)
	}
}
