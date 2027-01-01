package main

import (
	"errors"
	"maps"
	"path/filepath"
	"slices"

	"github.com/birdtable/skein/internal/app/rostertree"
	"github.com/birdtable/skein/internal/engine/host/process"
	"github.com/birdtable/skein/internal/jobs"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// jobSlots is process.Config's Slots: the queues of the machine file under d
// and who holds and waits in each, their folders and that file watched by n.
func jobSlots(d paths.Dirs, n notices) process.JobSlots {
	masks := &jobs.Masks{} // Read is the slot keeper's alone
	return process.JobSlots{
		Read:  func() ([]spec.SlotQueue, error) { return slotQueues(d, masks) },
		Moved: func() <-chan struct{} { return slotsMoved(d, n) },
	}
}

// slotQueues is each queue once, a pool's for all its jobs, commands masked;
// by masks; one that can't be read says why, and the others are read. No
// machine file is no queue.
func slotQueues(d paths.Dirs, masks *jobs.Masks) ([]spec.SlotQueue, error) {
	slots, err := queueSlots(d)
	if err != nil {
		return nil, err
	}
	var out []spec.SlotQueue
	var read []jobs.Queue // out's holders and waiters, masked in place
	for _, name := range slices.Sorted(maps.Keys(slots)) {
		q := spec.SlotQueue{Name: name, Slots: slots[name]}
		dir, err := jobs.Dir(d, name)
		if err == nil {
			q.Status, err = jobs.Read(dir, q.Slots)
		}
		if err != nil {
			q.Status, q.Unread = spec.SlotStatus{}, err.Error()
		}
		read = append(read, jobs.Queue{Status: q.Status})
		out = append(out, q)
	}
	masks.Look(read)
	return out, nil
}

// queueSlots is how many slots each queue of the machine file under d has.
func queueSlots(d paths.Dirs) (map[string]int, error) {
	path, err := d.MachineFile()
	if err != nil {
		return nil, err
	}
	c, err := rostertree.ReadMachine(path)
	if errors.Is(err, spec.ErrNoMachineFile) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return c.JobSlots(), nil
}

// slotsMoved watches each queue's folder, its waiters' folder and the machine
// file. One not there has nobody in it yet: the first job makes the queue's
// folder in <state>/jobs, watched too, and one that can't be watched is
// looked at within a minute.
func slotsMoved(d paths.Dirs, n notices) <-chan struct{} {
	watch := []string{filepath.Join(d.State, "jobs")}
	if path, err := d.MachineFile(); err == nil {
		watch = append(watch, path)
	}
	slots, _ := queueSlots(d) //nolint:errcheck // the look after this one says why it can't be read
	for name := range slots {
		if dir, err := jobs.Dir(d, name); err == nil {
			watch = append(watch, dir, filepath.Join(dir, "waiting"))
		}
	}
	for _, path := range watch {
		_ = n.Watch(path) //nolint:errcheck // not there yet, or looked at within a minute
	}
	return n.Moved()
}
