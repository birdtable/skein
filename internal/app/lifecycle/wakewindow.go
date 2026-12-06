package lifecycle

import "time"

// DefaultWakeWindow is how long the first note to an idle agent waits for
// more when no level sets wake_window.
const DefaultWakeWindow = 20 * time.Second

// A WakeNote is what the wake decision reads of a held note.
type WakeNote struct {
	// At is when the note was written.
	At time.Time
	// Urgent is a note that never waits: skein's own (a stop, a wind-down, a
	// stand-down) and a person's. The caller knows which sender is which; a
	// note from another agent is not urgent, so a report can wait for the
	// next.
	Urgent bool
}

// WakeWindow decides whether pending, the held notes, wake the agent at
// now. A window of 0 wakes per note; an urgent note wakes at once and takes
// the rest with it; otherwise the wake is due once the oldest note has
// waited the window. It returns whether to wake and, when not, when to ask
// again. No notes never wake. A clock behind the oldest note waits for it,
// never delivers early.
func WakeWindow(pending []WakeNote, window time.Duration, now time.Time) (bool, time.Time) {
	if len(pending) == 0 {
		return false, time.Time{}
	}
	if window <= 0 {
		return true, time.Time{}
	}
	oldest := pending[0].At
	for _, n := range pending {
		if n.Urgent {
			return true, time.Time{}
		}
		if n.At.Before(oldest) {
			oldest = n.At
		}
	}
	due := oldest.Add(window)
	if !now.Before(due) {
		return true, time.Time{}
	}
	return false, due
}
