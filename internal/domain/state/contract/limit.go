package contract

import (
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// TurnLimit is a failed turn's why when an account's usage limit ended it:
// the runtime's StopFailure error type. Any other why is a failed turn the
// Engine continues (internal/watch, Continue).
const TurnLimit = "rate_limit"

// LimitPrefix begins a limited agent's note, and LimitNote is the note of
// one whose reset was not read: limited, never idle (R5).
const (
	LimitPrefix = "limit, "
	LimitNote   = LimitPrefix + "reset unread"
)

// LimitAs is a limited agent's note from its account's windows at now:
// "limit, until 14:40Z", the latest reset of a full window still ahead,
// where read is that the account was read; LimitNote where it was not, or
// a full window has no reset read; and "" where none of its windows is
// full, so the limit has passed and the agent is plainly idle.
func LimitAs(read bool, windows []spec.UsageWindow, now time.Time) string {
	if !read {
		return LimitNote
	}
	var until time.Time
	for _, w := range windows {
		switch {
		case w.Pct == nil, *w.Pct < 100:
			// a window the account does not have (no five-hour one), or not full
		case w.Reset == nil:
			return LimitNote
		case w.Reset.After(now) && w.Reset.After(until):
			until = *w.Reset
		}
	}
	if until.IsZero() {
		return ""
	}
	return LimitPrefix + "until " + until.UTC().Format("15:04Z")
}
