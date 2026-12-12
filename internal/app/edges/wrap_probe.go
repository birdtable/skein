package edges

import (
	"context"
	"errors"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// probeLink is how the table of edges lists the probe runner.
var probeLink = Link{ //nolint:gochecknoglobals // a read-only table row, as the other wrappers
	Adapter:   "probe",
	Direction: localExecAndFiles,
	Protocol:  "process: a machine's [[probe]] command, once, on a bare environment",
	R9:        "open: a run that reads nothing tells nobody and is a ledger line",
}

var errProbeUnread = errors.New("the run read nothing")

// WrapProbe returns a spec.ProbeRun that runs through r, one edge event per
// run with the probe's name as its target, and registers probe in Linked.
// It changes no argument and no result; a run that read nothing is a failed
// edge, a command that exited non-zero is not (that is its answer).
func WrapProbe(run spec.ProbeRun, r *Recorder) spec.ProbeRun {
	_ = Register(probeLink) //nolint:errcheck // the same Link every time, so it cannot be refused
	return func(ctx context.Context, c spec.ProbeCmd) (res spec.ProbeResult) {
		_ = r.Call("probe", "run", c.Name, func() (Sent, error) { //nolint:errcheck // the result is the run's, the error only the edge's
			res = run(ctx, c)
			if res.Outcome == spec.ProbeUnread {
				return Sent{}, errProbeUnread
			}
			return Sent{}, nil
		})
		return res
	}
}
