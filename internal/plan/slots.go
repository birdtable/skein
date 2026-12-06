package plan

import (
	"slices"

	"github.com/birdtable/skein/internal/jobs"
	"github.com/birdtable/skein/internal/kernel/paths"
)

// SlotsHeld is how many of the machine's job slots, slots by job or pool
// name as machine.toml declares them (machine.Config.JobSlots), each of
// project's agents holds or waits for, in d's state folder, as skein job lists them, and a line
// for each job whose slots could not be read: an agent with a heavy run in hand is not idle for its lead, whatever
// its prompt shows (#3354). The second result is the agents with a run waiting
// on the disk floor (jobs.DiskQueue).
func SlotsHeld(d paths.Dirs, project string, slots map[string]int) (map[string]int, map[string]bool, []string) {
	n, unread := map[string]int{}, []string(nil)
	onDisk, err := diskWaits(d, project)
	if err != nil {
		unread = append(unread, "the jobs waiting on the disk: "+err.Error())
	}
	for agent := range onDisk {
		n[agent]++
	}
	for name, k := range slots {
		dir, err := jobs.Dir(d, name)
		if err == nil {
			var st jobs.Status
			if st, err = jobs.Read(dir, k); err == nil {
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
	dir, err := jobs.Dir(d, jobs.DiskQueue)
	if err != nil {
		return nil, err
	}
	st, err := jobs.Read(dir, jobs.DiskPlaces)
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
