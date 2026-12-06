package spec

import (
	"context"
	"fmt"
)

// Counts are the tokens a session used, as its runtime's transcript says:
// in, out, cache read and cache write, never a vendor's quota. Read is
// whether a transcript said them, so the zero value is unread, never 0
// tokens: a session whose transcript is missing or can't be parsed has
// no counts to add up, and is told as unread (R5).
type Counts struct {
	In, Out, CacheRead, CacheWrite int64
	// Read is whether a transcript said these counts; false is unread.
	Read bool
}

// CountsOf is t as read counts.
func CountsOf(t TranscriptTokens) Counts {
	return Counts{In: t.Input, Out: t.Output, CacheRead: t.CacheRead, CacheWrite: t.CacheWrite, Read: true}
}

// Unread is whether no transcript said these counts.
func (c Counts) Unread() bool { return !c.Read }

// Total is the four counts added up, false where they are unread.
func (c Counts) Total() (int64, bool) {
	if c.Unread() {
		return 0, false
	}
	return c.In + c.Out + c.CacheRead + c.CacheWrite, true
}

// String is the counts as a person reads them, "unread" where they are.
func (c Counts) String() string {
	if c.Unread() {
		return "unread"
	}
	return fmt.Sprintf("in %d, out %d, cache read %d, cache write %d", c.In, c.Out, c.CacheRead, c.CacheWrite)
}

// A TokenCounter is a runtime that can say what a session used, from its
// own transcript: unread Counts where it cannot say. A runtime without it
// has every session's counts unread.
type TokenCounter interface {
	Tokens(ctx context.Context, session SessionRef) Counts
}

// TokensOf is what rt says session used: unread where rt is no
// TokenCounter.
func TokensOf(ctx context.Context, rt Runtime, session SessionRef) Counts {
	if tc, ok := rt.(TokenCounter); ok {
		return tc.Tokens(ctx, session)
	}
	return Counts{}
}
