package contract

import (
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// TurnLimit is a failed turn's why when an account's usage limit ended it:
// the runtime's StopFailure error type. Any other why is a failed turn the
// Engine continues (internal/watch, Continue).
const TurnLimit = "rate_limit"

// TurnAccount is a failed turn's why when the session belongs to an account
// the machine has left, and AccountNote its agent's note: nothing was sent,
// and Claude Code asks which account to use at the next message, which a
// person answers.
const (
	TurnAccount = "other_account"
	AccountNote = "its account was switched: type any message in its session and choose the account to use"
)

// LimitPrefix begins a limited agent's note, and LimitNote is the note of
// one whose reset was not read: limited, never idle (R5).
const (
	LimitPrefix = "limit, "
	LimitNote   = LimitPrefix + "reset unread"
)

// LimitUntil is a limited agent's reset from its account's windows at now:
// the latest reset of a full window still ahead, where read is that the
// account was read. It is zero, the reset unread, where the account was not
// read, a full window has no reset read, or no full window with a reset
// ahead is read: a turn the limit ended is not taken as passed because the
// switcher shows no full window (R5).
func LimitUntil(read bool, windows []spec.UsageWindow, now time.Time) time.Time {
	if !read {
		return time.Time{}
	}
	var until time.Time
	for _, w := range windows {
		switch {
		case w.Pct == nil, *w.Pct < 100:
			// a window the account does not have (no five-hour one), or not full
		case w.Reset == nil:
			return time.Time{}
		case w.Reset.After(now) && w.Reset.After(until):
			until = *w.Reset
		}
	}
	return until
}

// LimitAs is a limited agent's note from its account's windows at now:
// "limit, until 14:40Z", its LimitUntil, or LimitNote where that is unread.
// The note goes when the agent's next turn begins, never on a reading.
func LimitAs(read bool, windows []spec.UsageWindow, now time.Time) string {
	until := LimitUntil(read, windows, now)
	if until.IsZero() {
		return LimitNote
	}
	return LimitPrefix + "until " + until.UTC().Format("15:04Z")
}
