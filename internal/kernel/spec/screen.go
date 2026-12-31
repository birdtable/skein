package spec

import "time"

// A Screen is what the OS says of the machine's screen, for the
// GUI guard: whether it is locked and whether a person used it lately. An
// answer the OS did not give is nil and its reason is in Unread, never a
// guess (R5).
type Screen struct {
	// Locked is whether the console session's screen is locked.
	Locked *bool
	// Input is whether a key or the pointer was used within the time the
	// reader was given.
	Input *bool
	// Unread says what the OS did not give, and why.
	Unread []string
}

// A ScreenReader reads the Screen, its Input as used within the time given.
type ScreenReader func(within time.Duration) Screen
