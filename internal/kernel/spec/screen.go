package spec

import (
	"context"
	"time"
)

// A Screen is the machine's screen as the OS reader last read it, for the
// GUI guard: whether it is locked and how long since a person last
// typed or moved the pointer. A figure the OS did not
// give is nil and its reason is in Unread, never a guess (R5).
type Screen struct {
	// Locked is whether the console session's screen is locked.
	Locked *bool
	// Idle is the time since the last keyboard or pointer input.
	Idle *time.Duration
	// Unread says what the OS did not give, and why.
	Unread []string
}

// A ScreenReader reads the Screen.
type ScreenReader func(ctx context.Context) Screen
