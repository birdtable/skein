package cmd

import (
	"time"

	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/plan"
)

// Boot is the machine's boot time, which tells a host crash from an exit.
func (r reading) Boot() (*time.Time, []string) {
	info := machineInfo(r.fl.Dirs.State)
	return info.Boot, info.Unread
}

func (l logLines) Runs(agent string) plan.Runs { return plan.Runs(ledger.RunsOf(l.lines, agent)) }
