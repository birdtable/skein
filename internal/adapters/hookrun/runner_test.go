package hookrun

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/spec/hookrunner"
)

// #1841: Runner keeps the HookRunner port's promises, as the fake does.
//
// What it costs when this fails: a hook the guard runs for real reads as a
// pass where the fake it was tested against read as a failure.
func TestRunnerKeepsThePort(t *testing.T) {
	t.Parallel()
	hookrunner.Contract(t, func(t *testing.T) hookrunner.Case {
		t.Helper()
		return hookrunner.Case{Runner: Runner{Dir: t.TempDir()}, OK: hookrunner.Hook{Name: "ok", Argv: []string{slowhook, "exit", "0", ""}}}
	})
}

// #1841: a hook past its context's deadline is ended there and reads as the
// deadline, which the guard judges by the hook's mode.
//
// What it costs when this fails: a closed hook that hangs reads as some
// other failure, or holds the call past its timeout.
func TestRunnerEndsAtTheDeadline(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()
	r := Runner{Dir: t.TempDir()}.Run(ctx, hookrunner.Hook{Name: "hangs", Argv: []string{slowhook, "hang"}}, spec.Event{})
	if !errors.Is(r.Err, context.DeadlineExceeded) || r.Exit != -1 {
		t.Errorf("a hook past its deadline: exit %d, %v, want -1 and DeadlineExceeded", r.Exit, r.Err)
	}
}
