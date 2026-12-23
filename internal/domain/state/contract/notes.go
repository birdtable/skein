package contract

import "strconv"

// What plan and status say of an agent that is down because skein put it down.
const (
	// AsleepNote is of an agent asleep and down.
	AsleepNote = "asleep: stood down idle; skein agent start wakes it, or a note sent to it"
	// ParkedNote is of an agent parked and down.
	ParkedNote = "paused: closed at its prompt, its worktree kept; skein agent start resumes it, or a note sent to it"
)

// BackgroundNote is of a session whose turn ended on n background tasks
// that the runtime still runs.
func BackgroundNote(n int) string {
	if n == 1 {
		return "its background task runs"
	}
	return strconv.Itoa(n) + " background tasks run"
}
