package cmd

import (
	"time"

	"github.com/birdtable/skein/internal/app/statusread"
	"github.com/birdtable/skein/internal/jobs"
	"github.com/birdtable/skein/internal/kernel/paths"
)

// printStalled says each heavy-job slot that one of project's agents holds
// with a run that has used no CPU time for its job's stall_after, and what
// could not be read of the slots (#396).
func printStalled(d paths.Dirs, project string, now time.Time) {
	mc, _ := machineConfig(d) //nolint:errcheck // no machine.toml: the defaults, and no slots
	slots, unread, why := jobs.StalledRead(d, project, mc.Jobs, now)
	printEach(con.Attn, "", statusread.StalledLines(slots))
	printEach(con.Note, "not read: ", statusread.UnreadSlotLines(unread, why))
}
