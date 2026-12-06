package cmd

import (
	"path/filepath"

	"github.com/birdtable/skein/internal/app/prune"
	"github.com/birdtable/skein/internal/kernel/paths"
)

// diskLines is the disk of project, for status and report (#3481): nothing
// where skein's state folder is not known.
func diskLines(d paths.Dirs, project string) []string {
	if d.State == "" {
		return nil
	}
	c, err := thisMachineConfig(d)
	return prune.Said(machineInfo(d.State).Disk, c.DiskLimits(), err, filepath.Join(d.State, project, "agents"), project)
}
