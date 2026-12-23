package nowline

import (
	"fmt"
	"time"

	"github.com/birdtable/skein/internal/facts/runlog"
	"github.com/birdtable/skein/internal/kernel/forgelimit"
)

// LimitSaid is the forge's shared limit as status and the app say it of
// project at now: until when nothing is asked, and how many of its run-log
// lines wait on this machine for that; "" while skein may ask. waits is
// whether any does, or whether one does was not read.
func LimitSaid(state, project string, now time.Time) (said string, waits bool) {
	if said = forgelimit.Line(state, now); said == "" {
		return "", false
	}
	k := Keeping(Runs{}, state, project).Kept
	if k.Dir == "" {
		return said, false
	}
	held, err := k.Waiting()
	switch {
	case runlog.Unlisted(err):
		return said + "; whether a run-log line waits here was not read: " + err.Error(), true
	case len(held) == 0:
		return said, false
	case len(held) == 1:
		return said + "; 1 run-log line waits here and is written after that", true
	}
	return said + fmt.Sprintf("; %d run-log lines wait here and are written after that", len(held)), true
}
