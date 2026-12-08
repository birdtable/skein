package engineclient

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"time"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// MachineSumsAt is the read of the sums of the machine's events through
// the socket under state, where the machine's database is there. With
// none, skein-engine never held a call of this machine's, and the read
// answers none and dials nothing.
func MachineSumsAt(state string) spec.MachineEventSums {
	if !machineDatabaseThere(paths.Dirs{State: state}) {
		return noSums{}
	}
	return AtSocket(state)
}

// machineDatabaseThere is whether the machine's database under d is
// there; a path that cannot be read is taken as there, and skein-engine
// asked.
func machineDatabaseThere(d paths.Dirs) bool {
	p, err := d.MachineDatabase()
	if err != nil {
		return true
	}
	_, err = os.Stat(p)
	return !errors.Is(err, fs.ErrNotExist)
}

// noSums is the sums of a machine with no database: none.
type noSums struct{}

// MachineEventSums is no sums.
func (noSums) MachineEventSums(context.Context, string, time.Time, time.Time) ([]spec.EventSum, error) {
	return nil, nil
}
