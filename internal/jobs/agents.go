package jobs

import (
	"slices"

	"github.com/birdtable/skein/internal/kernel/paths"
)

// AgentsHolding is how many of the machine's job slots, slots by job or pool
// name as machine.toml declares them (machine.Config.JobSlots), each of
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
	for name, k := range slots {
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

// HolderPIDs are the pids of the `skein job` processes that hold a slot of
// project's, by agent: the roots of the trees whose CPU is a job's. The
// second result is why a slot could not be read, in which case the pids of
// the others are still given and the caller reads that agent's outside-job
// CPU as unread.
func HolderPIDs(d paths.Dirs, project string, slots map[string]int) (map[string][]int, []string) {
	pids, unread := map[string][]int{}, []string(nil)
	for name, k := range slots {
		dir, err := Dir(d, name)
		if err == nil {
			var st Status
			if st, err = Read(dir, k); err == nil {
				for _, h := range st.Holders {
					if h.Project == project && h.Agent != "" && h.PID > 0 && h.Slot >= 0 {
						pids[h.Agent] = append(pids[h.Agent], h.PID)
					}
				}
				continue
			}
		}
		unread = append(unread, "job "+name+"'s slots: "+err.Error())
	}
	slices.Sort(unread)
	return pids, unread
}
