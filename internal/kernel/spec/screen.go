package spec

import (
	"context"
	"time"
)

// A Screen is the machine's screen as the OS reader last read it, for the
// GUI guard (#3592): whether it is locked, how long since a person last
// typed or moved the pointer, and the app in front. A figure the OS did not
// give is nil or "" and its reason is in Unread, never a guess (R5).
type Screen struct {
	// Locked is whether the console session's screen is locked.
	Locked *bool
	// Idle is the time since the last keyboard or pointer input.
	Idle *time.Duration
	// Front is the frontmost app's name, read only when asked for.
	Front string
	// Unread says what the OS did not give, and why.
	Unread []string
}

// A ScreenReader reads the Screen; front asks for the frontmost app too.
type ScreenReader func(ctx context.Context, front bool) Screen
