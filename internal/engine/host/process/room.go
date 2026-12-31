package process

import (
	"context"
	"errors"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// Machine is what the machine's database keeps, as the door reaches it and
// Config's HandMachine hands it over: each refused where the engine opened
// no database of the machine.
type Machine interface {
	Room() (spec.MachineRoom, error)
	JobHistory() (spec.JobHistory, error)
	MachineEvents() (spec.MachineEvents, error)
	Sizes() (spec.DatabaseSizeReader, error)
}

var _ Machine = (*Fleets)(nil)

// Room is what the machine's agents and jobs hold of the things it shares,
// in the machine's database, refused where the engine opened none.
func (f *Fleets) Room() (spec.MachineRoom, error) {
	r, ok := f.machine.(spec.MachineRoom)
	if !ok {
		return nil, errors.New("this engine has no machine's database open, so nothing held is kept")
	}
	return r, nil
}

// JobHistory is skein job's runs, in the machine's database, refused where
// the engine opened none, each write dropping the runs older than the
// machine keeps.
func (f *Fleets) JobHistory() (spec.JobHistory, error) {
	f.mu.Lock()
	h, ok := f.machine.(spec.JobHistory)
	f.mu.Unlock()
	if !ok {
		return nil, errors.New("this engine has no machine's database open, so no job run is kept")
	}
	return keptFor{JobHistory: h, keep: f.jobKeep, now: f.now}, nil
}

// ProjectRows is the machine's registry of projects, in the machine's
// database, refused where the engine opened none.
func (f *Fleets) ProjectRows() (spec.ProjectRows, error) {
	f.mu.Lock()
	p, ok := f.machine.(spec.ProjectRows)
	f.mu.Unlock()
	if !ok {
		return nil, errors.New("this engine has no machine's database open, so no fleet is kept")
	}
	return p, nil
}

// keptFor is a job history whose writes drop the runs started longer ago
// than keep says, where it is set.
type keptFor struct {
	spec.JobHistory
	keep func() time.Duration
	now  func() time.Time
}

// KeepJobRun is spec.JobHistory's: r, and the drop of the runs before the
// later of before and the machine's keep.
func (k keptFor) KeepJobRun(ctx context.Context, r spec.JobRun, before time.Time) error {
	if k.keep != nil {
		if d := k.keep(); d > 0 {
			if cut := k.now().Add(-d); cut.After(before) {
				before = cut
			}
		}
	}
	return k.JobHistory.KeepJobRun(ctx, r, before)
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
