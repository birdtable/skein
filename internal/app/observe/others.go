package observe

import (
	observed "github.com/birdtable/skein/internal/app/observe/contract"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// Others are reads as sessions no agent claims, in the order read: each one's
// folder, its state by its record alone, and why. One whose process is gone,
// or a finished background session, runs nothing and is left out. One whose
// record could not be read stays, unknown and saying why (R5): it may be a
// session that runs. alive is each reading's liveness.
func Others(reads []spec.SessionRead, alive func(spec.SessionRead) spec.Tri) []observed.Other {
	var out []observed.Other
	for _, rd := range reads {
		runs := alive(rd)
		if runs == spec.No || (rd.Err == nil && rd.Record.PID <= 0 && rd.Record.BgState != "") {
			continue
		}
		d := Session(rd, runs)
		out = append(out, observed.Other{PID: rd.PID(), Cwd: rd.Record.Cwd, Name: rd.Record.Name, State: d.State, Why: d.Why, Runs: runs, Err: rd.Err})
	}
	return out
}
