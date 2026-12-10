package worker

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/birdtable/go-proc/proc"
)

// A worker starts below the Engine's answers. Where the system refuses that,
// before anything ran, the worker's log says so and it runs at the Engine's
// own priority; any other error is the worker's and starts nothing twice.
//
// What it costs when this fails: the refusal is silent, or a worker that
// never started is taken for one that ended.
func TestAWorkerSaysWhenItRunsAtTheEnginesPriority(t *testing.T) {
	t.Parallel()
	var seen []proc.Priority
	refuse := func(_ context.Context, c proc.Cmd) (proc.Result, error) {
		seen = append(seen, c.Priority)
		if c.Priority == proc.PriorityLow {
			return proc.Result{}, fmt.Errorf("the helper: %w", proc.ErrNotHeld)
		}
		return proc.Result{}, nil
	}
	var said strings.Builder
	if _, err := runAtLow(t.Context(), &said, proc.Cmd{Priority: proc.PriorityLow}, refuse); err != nil {
		t.Fatal(err)
	}
	if want := []proc.Priority{proc.PriorityLow, proc.PriorityNormal}; !slices.Equal(seen, want) {
		t.Errorf("started at %v, want %v", seen, want)
	}
	if !strings.Contains(said.String(), "does not start the worker below the Engine's priority") {
		t.Errorf("the worker's log says %q, which does not say it runs at the Engine's own priority", said.String())
	}
	seen = nil
	boom := errors.New("boom")
	_, err := runAtLow(t.Context(), nil, proc.Cmd{Priority: proc.PriorityLow}, func(_ context.Context, c proc.Cmd) (proc.Result, error) {
		seen = append(seen, c.Priority)
		return proc.Result{}, boom
	})
	if !errors.Is(err, boom) || len(seen) != 1 {
		t.Errorf("another error: started %v, err %v; want one start and the error", seen, err)
	}
}
