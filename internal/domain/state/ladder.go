package state

import (
	"errors"
	"strings"

	"github.com/birdtable/skein/internal/domain/state/contract"
)

// errNotItsWord is a process-table reading of a state the runtime alone
// can give (R5).
var errNotItsWord = errors.New("the process table says whether the process runs, not what it is doing")

// Resolve climbs the status ladder (R5; its rungs are the
// contract's) and gives the status from readings, for a runtime whose
// highest rung is highest: rungs above it are not the runtime's and are not
// read. The first rung from highest down that spoke gives the status. An
// unread rung is passed over and named. A process-table reading of
// anything but Exited is passed over as unread too, so a status the runtime
// did not give is never taken for one it did. With no rung speaking, the
// status is Unknown.
func Resolve(highest contract.Rung, readings map[contract.Rung]contract.Reading) contract.Resolution {
	var unread []string
	for _, r := range contract.Rungs() {
		if r < highest {
			continue
		}
		got := readings[r]
		if got.Err == nil && got.Spoke && r == contract.RungProcess && got.State != contract.Exited {
			got.Err = errNotItsWord
		}
		switch {
		case got.Err != nil:
			unread = append(unread, r.String()+" unread: "+got.Err.Error())
		case got.Spoke:
			return contract.Resolution{State: got.State, Rung: r, Spoke: true, Why: strings.Join(unread, "; ")}
		}
	}
	why := "no rung spoke"
	if len(unread) > 0 {
		why += ": " + strings.Join(unread, "; ")
	}
	return contract.Resolution{State: contract.Unknown, Why: why}
}
