package cmd

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// noHolds are the holds of a state folder that keeps none: a write fails with
// err, and a read with read.
type noHolds struct{ err, read error }

func (n noHolds) Holds(context.Context, string) ([]spec.StopHold, error) { return nil, n.read }
func (n noHolds) PutHolds(context.Context, []spec.StopHold, bool) error  { return n.err }
func (n noHolds) ReleaseHolds(context.Context, string, []string, string) ([]string, error) {
	return nil, n.err
}

// Where no Engine ever ran there is no round to hold an agent from: a stop
// goes on without a hold, claims none, and with nothing running is done. An
// Engine that did run and does not answer still refuses it, for its next
// round would start the agents again.
//
// What it costs when this fails: skein fleet stop on a machine with nothing
// running ends 1 over a hold nobody needs; or says it holds an agent down
// that the first Engine to run would start.
func TestAStopWhereNoEngineEverRanHoldsNothing(t *testing.T) { //nolint:paralleltest // serial: it swaps the holds' wiring and con.DryRun()
	p := newProject(t, parkRoster)
	dryRun(t, false)
	stop := func(holds noHolds, o StopOptions) (string, int) {
		t.Helper()
		restore := spec.RegisterHolds(func(string) spec.HoldRows { return holds })
		defer restore()
		o.File, o.Wait = p.file, settleWait
		return capture(t, func() int { return Stop(o) })
	}
	for what, o := range map[string]StopOptions{"the fleet's stop": {All: true}, "the agent's stop": {Name: "builder"}} {
		out, code := stop(noHolds{spec.ErrEngineNeverRan, spec.ErrEngineNeverRan}, o)
		if code != 0 || !strings.Contains(out, "not running") || strings.Contains(out, "held builder down") {
			t.Errorf("%s where no Engine ever ran: exit %d, want 0, not running, and no hold claimed\n%s", what, code, out)
		}
	}
	out, code := stop(noHolds{err: errors.New("the Engine: no answer")}, StopOptions{All: true})
	if code == 0 || !strings.Contains(out, "could not hold builder down") {
		t.Errorf("a hold an Engine did not take: exit %d, want a refusal\n%s", code, out)
	}
}
