package contract

// What plan and status say of an agent that is down because skein put it down.
const (
	// AsleepNote is of an agent asleep and down.
	AsleepNote = "asleep: stood down idle; skein start wakes it, or a note sent to it"
	// ParkedNote is of an agent parked and down.
	ParkedNote = "parked: closed at its prompt, its worktree kept; skein start resumes it, or a note sent to it"
)
