package spec

import (
	"context"
	"testing"
)

// Counts no transcript said are unread, never 0 tokens: the zero value, a
// session whose transcript is missing, reads unread, totals to nothing
// and is told as unread; counts read from a transcript, 0 among them,
// are counts.
//
// What it costs when this fails: a session whose transcript is gone reads
// as one that used no tokens, and a sum over the fleet is short with no
// word of it.
func TestCountsUnread(t *testing.T) {
	t.Parallel()
	var zero Counts
	if !zero.Unread() {
		t.Error("the zero Counts reads as read")
	}
	if n, ok := zero.Total(); ok {
		t.Errorf("the zero Counts totals %d tokens, want unread", n)
	}
	if s := zero.String(); s != "unread" {
		t.Errorf("the zero Counts says %q, want unread", s)
	}
	none := CountsOf(TranscriptTokens{})
	if n, ok := none.Total(); none.Unread() || !ok || n != 0 {
		t.Errorf("a read transcript of no tokens: unread %v, total %d %v, want read 0", none.Unread(), n, ok)
	}
	c := CountsOf(TranscriptTokens{Input: 1, Output: 2, CacheRead: 3, CacheWrite: 4})
	if c.Unread() || c.In != 1 || c.Out != 2 || c.CacheRead != 3 || c.CacheWrite != 4 {
		t.Errorf("CountsOf: %+v", c)
	}
	if n, ok := c.Total(); !ok || n != 10 {
		t.Errorf("Total: %d %v, want 10", n, ok)
	}
	if s := c.String(); s != "in 1, out 2, cache read 3, cache write 4" {
		t.Errorf("String: %q", s)
	}
}

// counting is a runtime that says every session used c; bare is one with
// no TokenCounter. Neither is started: the embedded Runtime is nil.
type (
	counting struct {
		Runtime
		c Counts
	}
	bare struct{ Runtime }
)

func (r counting) Tokens(context.Context, SessionRef) Counts { return r.c }

// TokensOf asks a runtime that counts, and a runtime that cannot has every
// session's counts unread, never 0.
func TestTokensOfARuntimeWithoutThePortIsUnread(t *testing.T) {
	t.Parallel()
	ref := SessionRef{Runtime: "acme", ID: "s1"}
	if c := TokensOf(t.Context(), bare{}, ref); !c.Unread() {
		t.Errorf("a runtime with no TokenCounter: %v, want unread", c)
	}
	want := CountsOf(TranscriptTokens{Input: 5})
	if c := TokensOf(t.Context(), counting{c: want}, ref); c != want {
		t.Errorf("a counting runtime: %v, want %v", c, want)
	}
}
