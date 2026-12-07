package process

import (
	"errors"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// Room is what the machine's agents and jobs hold of the things it shares,
// in the machine's database, refused where the engine opened none.
func (f *Fleets) Room() (spec.MachineRoom, error) {
	r, ok := f.machine.(spec.MachineRoom)
	if !ok {
		return nil, errors.New("this engine has no machine's database open, so nothing held is kept")
	}
	return r, nil
}

// MachineEvents is the write of the events no fleet holds, into the
// machine's database, refused where the engine opened none.
func (f *Fleets) MachineEvents() (spec.MachineEvents, error) {
	m, ok := f.machine.(spec.MachineEvents)
	if !ok {
		return nil, errors.New("this engine has no machine's database open, so no event of the machine is kept")
	}
	return m, nil
}

// MachineEventSums is the read of the sums of the events no fleet holds,
// from the machine's database, refused where the engine opened none.
func (f *Fleets) MachineEventSums() (spec.MachineEventSums, error) {
	m, ok := f.machine.(spec.MachineEventSums)
	if !ok {
		return nil, errors.New("this engine has no machine's database open, so no event of the machine is read")
	}
	return m, nil
}
