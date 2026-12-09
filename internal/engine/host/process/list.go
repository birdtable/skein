package process

// The list of fleets the engine owns, so a new process owns them again:
// Config's List where it has one, else the machine's database, which keeps
// it in its fleets table. Own and LetGo write it, each under the lock
// they hold, and the workers' reading follows it.

import (
	"context"
	"errors"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// listOf is the list c keeps fl's fleets on: c.List where it is set, else
// the machine's database fl has open, as a restore leaves it; nil where
// the engine keeps none.
func listOf(c Config, fl *Fleets) spec.FleetList {
	if c.List != nil {
		return c.List
	}
	if _, ok := fl.machine.(fleetLister); !ok {
		return nil
	}
	return machineList{f: fl}
}

// fleetLister is a machine's database that keeps the list of fleets.
type fleetLister interface{ FleetList() spec.FleetList }

// machineList is the list in the machine's database f has open, read at
// each call, so a restore's new database is the one read. Its callers hold
// f.mu, or call before the door opens.
type machineList struct{ f *Fleets }

// errNoList is an engine whose machine's database keeps no list.
var errNoList = errors.New("this engine has no machine's database open, so no list of fleets is kept")

func (m machineList) list() (spec.FleetList, error) {
	l, ok := m.f.machine.(fleetLister)
	if !ok {
		return nil, errNoList
	}
	return l.FleetList(), nil
}

// Read is spec.FleetList's.
func (m machineList) Read(ctx context.Context) ([]spec.Fleet, error) {
	l, err := m.list()
	if err != nil {
		return nil, err
	}
	return l.Read(ctx)
}

// Hand is spec.FleetList's.
func (m machineList) Hand(ctx context.Context, fl spec.Fleet) (bool, error) {
	l, err := m.list()
	if err != nil {
		return false, err
	}
	return l.Hand(ctx, fl)
}

// Take is spec.FleetList's.
func (m machineList) Take(ctx context.Context, name string) (bool, error) {
	l, err := m.list()
	if err != nil {
		return false, err
	}
	return l.Take(ctx, name)
}
