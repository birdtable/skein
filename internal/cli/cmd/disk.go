package cmd

import (
	"time"

	"github.com/birdtable/skein/internal/app/prune"
	"github.com/birdtable/skein/internal/kernel/paths"
)

// diskLines is the disk of project, walked, or as the Engine last weighed it
// when kept (status): nothing where skein's state folder is not known.
func diskLines(d paths.Dirs, project string, kept bool) []string {
	if d.State == "" {
		return nil
	}
	c, err := thisMachineConfig(d)
	return prune.Said(MachineInfo(d.State).Disk, c.DiskLimits(), err, prune.Agents{Dirs: d, Project: project, Kept: kept, Now: time.Now()})
}

// diskPast is diskLines, walked, and a warning for each agent whose scratch and tmp
// hold more than machine.toml's [guards] scratch limits.
func diskPast(d paths.Dirs, project string) (lines, warnings []string) {
	if d.State == "" {
		return nil, nil
	}
	c, err := thisMachineConfig(d)
	var past prune.Past
	past.Bytes, past.Files = c.Guards.ScratchWarn()
	return prune.SaidPast(MachineInfo(d.State).Disk, c.DiskLimits(), err, prune.Agents{Dirs: d, Project: project, Now: time.Now()}, past)
}
