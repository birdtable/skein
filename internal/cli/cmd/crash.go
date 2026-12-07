package cmd

import (
	"time"

	"github.com/birdtable/skein/internal/facts/ledger"
)

// Boot is the machine's boot time, which tells a host crash from an exit.
func (r reading) Boot() (*time.Time, []string) {
	info := machineInfo(r.fl.Dirs.State)
	return info.Boot, info.Unread
}

func (l logLines) LastRan(agent string) time.Time { return ledger.LastRan(l.lines, agent) }
