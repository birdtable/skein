package prune

import (
	"fmt"
	"time"

	"github.com/birdtable/skein/internal/kernel/clock"
)

// A Wait is when the latest wait on the disk floor still waiting began (At,
// zero for none), and whose (By).
type Wait struct {
	At time.Time
	By string
}

// Due is why the Engine's prune runs at now, "" where it does not: every
// since the last, or onFloor since the last while the disk is below its
// floor, or at once where a wait on the floor, a start's or a job's, began
// after the last (asked), so the round that sees the wait prunes for it. A
// last that could not be read is no prune yet, so one runs.
func Due(last time.Time, below bool, now time.Time, every, onFloor time.Duration, asked Wait) string {
	since := now.Sub(last)
	switch {
	case last.IsZero():
		return "no prune has run on this machine yet"
	case since >= every:
		return fmt.Sprintf("prune_every, %s, has passed since the last, at %s", every, clock.HM(last))
	case below && since >= onFloor:
		return fmt.Sprintf("the disk is below its floor, and prune_floor_every, %s, has passed since the last, at %s", onFloor, clock.HM(last))
	case asked.At.After(last):
		return fmt.Sprintf("%s began to wait on the disk floor at %s, after the last prune, at %s", asked.By, clock.HM(asked.At), clock.HM(last))
	}
	return ""
}

// Next is when Due next runs a prune by the clock alone: every past the
// last, or onFloor past it while the disk is below its floor. Zero is now:
// none has run yet.
func Next(last time.Time, below bool, every, onFloor time.Duration) time.Time {
	if last.IsZero() {
		return time.Time{}
	}
	if below {
		every = min(every, onFloor)
	}
	return last.Add(every)
}

// cutPause is how long after a prune was cut the next goes on from what it
// walked: a walk longer than its limit takes a part of the machine's time and
// not all of it.
const cutPause = 10 * time.Minute

// calm is how long after its fleet's loop began a prune the disk does not wait
// for holds back: a start is when every fleet's rounds read the most.
const calm = 30 * time.Minute

// notBefore is when a prune that is due may begin: cutPause past cut, when the
// last run that did not finish ended, and calm past began, or every where that
// is shorter, unless the disk waits for it. Zero is at once: a cut before last,
// a prune that finished, holds nothing back.
func notBefore(last, cut, began time.Time, every time.Duration, disk bool) time.Time {
	var at time.Time
	if cut.After(last) {
		at = cut.Add(cutPause)
	}
	if began.IsZero() || disk {
		return at
	}
	if quiet := began.Add(min(calm, every)); quiet.After(at) {
		at = quiet
	}
	return at
}
