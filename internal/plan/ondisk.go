package plan

import "github.com/birdtable/skein/internal/kernel/spec"

// OnDiskFloor is the agents p queues on the disk floor: the starts whose
// wait has the Engine prune in their round.
func (p Plan) OnDiskFloor() []string {
	var on []string
	for _, a := range p.Actions {
		if a.Do == Queued && a.Guard == spec.GuardDisk {
			on = append(on, a.Agent)
		}
	}
	return on
}

// OnMemory is whether p queued a start on the memory guard, so a watch
// reads memory until it frees.
func (p Plan) OnMemory() bool {
	for _, a := range p.Actions {
		if a.Do == Queued && a.Guard == spec.GuardMemory {
			return true
		}
	}
	return false
}

// OnMachineRoom is whether p queued a start on what the machine's fleets
// share, the machine cap, memory or the disk, so another fleet's end may make
// its room.
func (p Plan) OnMachineRoom() bool {
	for _, a := range p.Actions {
		if a.Do == Queued && (a.Guard == spec.GuardMachine || a.Guard == spec.GuardMemory || a.Guard == spec.GuardDisk) {
			return true
		}
	}
	return false
}
