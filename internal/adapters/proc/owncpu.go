package proc

import (
	"time"

	gp "github.com/birdtable/go-proc/proc"
)

// OwnCPU is this process's own CPU time since it started, user and system,
// as go-proc reads it: its children's left out. A system go-proc reads none
// of is an error, which leaves the reading unread, never 0.
func OwnCPU() (time.Duration, error) { return gp.OwnCPU() }
