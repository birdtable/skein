package jobs

import (
	"maps"
	"slices"

	"github.com/birdtable/skein/internal/kernel/paths"
)

// AgentsHolding is how many of the machine's job slots, slots by job or pool
// name as machine.toml declares them (roster.Machine.JobSlots), each of
// project's agents holds or waits for, in d's state folder, as skein job lists them, and a line
// for each job whose slots could not be read: an agent with a heavy run in hand is not idle for its lead, whatever
// its prompt shows. The second result is the agents with a run waiting
// on the disk floor (DiskQueue).
func AgentsHolding(d paths.Dirs, project string, slots map[string]int) (map[string]int, map[string]bool, []string) {
	n, unread := map[string]int{}, []string(nil)
	onDisk, err := diskWaits(d, project)
	if err != nil {
		unread = append(unread, "the jobs waiting on the disk: "+err.Error())
	}
	for agent := range onDisk {
		n[agent]++
	}
	queues := maps.Clone(slots)
	if queues == nil {
		queues = map[string]int{}
	}
	queues[MemoryQueue] = 1 // a run waiting on memory is in hand too
	for name, k := range queues {
		dir, err := Dir(d, name)
		if err == nil {
			var st Status
			if st, err = Read(dir, k); err == nil {
				for _, h := range append(st.Holders, st.Waiting...) {
					if h.Project == project && h.Agent != "" {
						n[h.Agent]++
					}
				}
				continue
			}
		}
		unread = append(unread, "job "+name+"'s slots: "+err.Error()+", so no idle notice goes for an agent that may hold one")
	}
	slices.Sort(unread)
	return n, onDisk, unread
}

// diskWaits is project's agents with a run waiting on the disk floor.
func diskWaits(d paths.Dirs, project string) (map[string]bool, error) {
	dir, err := Dir(d, DiskQueue)
	if err != nil {
		return nil, err
	}
	st, err := Read(dir, DiskPlaces)
	if err != nil {
		return nil, err
	}
	on := map[string]bool{}
	for _, h := range st.Holders {
		if h.Project == project && h.Agent != "" {
			on[h.Agent] = true
		}
	}
	return on, nil
}
