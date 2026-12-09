package plan

import "github.com/birdtable/skein/internal/kernel/spec"

// OnDiskFloor is the agents p queues on the disk floor: the starts whose
// wait has the Engine prune in their round (#4697).
func (p Plan) OnDiskFloor() []string {
	var on []string
	for _, a := range p.Actions {
		if a.Do == Queued && a.Guard == spec.GuardDisk {
			on = append(on, a.Agent)
		}
	}
	return on
}
