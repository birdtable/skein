package proc

import (
	"context"
	"strings"
	"testing"

	gp "github.com/birdtable/go-proc/proc"
)

// A pgrep that cannot list the processes does not say there is no hold, so
// no second one is started, on either system, and the start event says why.
// The look is handed pgrep's exit 3, and runs no program.
//
// What it costs when this fails: every session start on a faulty host adds
// another hold, and the event calls each a first one.
func TestALookThatFailsStartsNoSecondHold(t *testing.T) {
	t.Parallel()
	args := []string{"/no/such/hold", "4711"}
	look := func([]string) (bool, error) {
		return holdLook(func(context.Context, gp.Cmd) (gp.Result, error) { return gp.Result{Code: 3}, nil }, args)
	}
	if there, err := look(args); there || err == nil {
		t.Fatalf("a pgrep that exits 3: there %v, %v", there, err)
	}
	got := holdAwake(4711, inhibitor{
		lookPath: func(string) (string, error) { return args[0], nil },
		running:  look,
		start: func(a []string) (started, error) {
			t.Errorf("a hold was started after a failed look: %q", a)
			return started{}, nil
		},
	})
	if !strings.HasPrefix(got, "unheld: could not look for a hold") || !strings.Contains(got, "3") {
		t.Errorf("the start event says %q", got)
	}
}
