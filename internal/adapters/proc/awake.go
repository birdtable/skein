package proc

import (
	"context"
	"errors"

	"github.com/birdtable/go-proc/awake"
	goproc "github.com/birdtable/go-proc/proc"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// HoldAwake keeps the machine from idle sleep while the process pid runs,
// through go-proc's awake.Hold, and says what it did: spec.AwakeHeld, or why
// it is unheld. The hold ends when pid ends, so a park, a stop or a crash
// ends it with the session's process, and it needs no release: it is asked
// with no deadline, since the end of its context would end the hold, and the
// hook's own deadline bounds the wait. It fails open (R9): a machine with no
// way to hold, or one that refuses the hold, as polkit refuses an ssh or
// headless session, goes on, and the start's event says it may sleep. Where
// a hold ends with the process that asked it (awake.OutlivesCaller false, a
// Windows power request), the hook, which exits at once, holds nothing past
// itself: the hold is let go and the event says unheld, and why.
func HoldAwake(pid int) string {
	release, err := awake.Hold(context.Background(), pid) //nolint:forbidigo // the hold outlives the hook, until pid ends: no caller's context may end it
	return said(release, err, awake.OutlivesCaller)
}

// said is what a hold's start says, where a hold outlives (or not) the
// process that asked it.
func said(release func() error, err error, outlives bool) string {
	const sleeps = ", so the machine may sleep while the session works"
	switch {
	case err == nil && !outlives:
		if rerr := release(); rerr != nil {
			return "unheld: a hold here ends with the hook that asked it, and its release failed" + sleeps + ": " + rerr.Error()
		}
		return "unheld: a hold here ends with the hook that asked it, not with the session" + sleeps
	case err == nil:
		return spec.AwakeHeld
	case errors.Is(err, errors.ErrUnsupported):
		return "unheld: no hold on this machine" + sleeps + ": " + err.Error()
	case errors.Is(err, goproc.ErrNoProcess):
		return "unheld: the session's process has ended: " + err.Error()
	}
	return "unheld: the hold did not start" + sleeps + ": " + err.Error()
}
