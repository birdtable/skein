package prune

import "time"

// Due is whether the Engine's prune runs at now (#4697): every since the
// last, or onFloor since the last while the disk is below its floor, or at
// once where a wait on the floor, a start's or a job's, began after the last
// (asked), so the round that sees the wait prunes for it. A last that could
// not be read is no prune yet, so one runs.
func Due(last time.Time, below bool, now time.Time, every, onFloor time.Duration, asked time.Time) bool {
	since := now.Sub(last)
	return last.IsZero() || since >= every || (below && since >= onFloor) || asked.After(last)
}
