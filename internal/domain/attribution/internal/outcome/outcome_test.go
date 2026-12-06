package outcome

import (
	"slices"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/domain/attribution/contract"
)

var t0 = time.Date(2026, 11, 4, 9, 0, 0, 0, time.UTC)

func at(minutes int) *time.Time {
	t := t0.Add(time.Duration(minutes) * time.Minute)
	return &t
}

var (
	closed = func(when *time.Time) contract.Claim {
		return contract.Claim{Source: contract.SourceLedger, Kind: "closed", At: when}
	}
	proven = func(when *time.Time) contract.Claim {
		return contract.Claim{Source: contract.SourceRunLog, Kind: "proven", Ref: "docs/runs/2026-11-04.md:12", At: when}
	}
	merged = func(when *time.Time) contract.Claim {
		return contract.Claim{Source: contract.SourceForge, Kind: "merged", Ref: "example/acme#12", At: when}
	}
)

// A run's outcome is the claim spoken last; at the same time the precedence
// table decides, the forge over the run logs over the ledger; a claim with
// no time loses to any with one and is never given one; and the answer is
// the same whatever order the claims come in.
//
// What it costs when this fails: a run the forge merged after skein closed
// it reads closed, or one closed after its merge reads merged, and the
// report counts work done as work dropped.
func TestOutcomePrecedence(t *testing.T) {
	for _, c := range []struct {
		name   string
		claims []contract.Claim
		kind   string
		unread bool
	}{
		{"a merge after a close", []contract.Claim{closed(at(0)), merged(at(5))}, "merged", false},
		{"a close after a merge: the later source speaks last", []contract.Claim{merged(at(0)), closed(at(5))}, "closed", false},
		{"a proof after a merge", []contract.Claim{merged(at(0)), proven(at(1)), closed(at(-3))}, "proven", false},
		{"a merge and a close at once: the forge outranks the ledger", []contract.Claim{closed(at(0)), merged(at(0))}, "merged", false},
		{"a proof and a close at once: the run logs outrank the ledger", []contract.Claim{closed(at(0)), proven(at(0))}, "proven", false},
		{"a merge and a proof at once: the forge outranks the run logs", []contract.Claim{proven(at(0)), merged(at(0))}, "merged", false},
		{"a merge with no time and an earlier close with one", []contract.Claim{merged(nil), closed(at(0))}, "closed", false},
		{"only claims with no time: the table decides", []contract.Claim{closed(nil), merged(nil), proven(nil)}, "merged", true},
		{"a source the table does not list, at once with the ledger", []contract.Claim{{Source: "pager", Kind: "paged", At: at(0)}, closed(at(0))}, "closed", false},
		{"one claim", []contract.Claim{proven(at(0))}, "proven", false},
	} {
		got := Of(c.claims)
		if got.Kind != c.kind || got.Unread != c.unread || got.Open() {
			t.Errorf("%s: %+v, want %s (unread %v)", c.name, got, c.kind, c.unread)
		}
		back := slices.Clone(c.claims)
		slices.Reverse(back)
		if again := Of(back); again != got {
			t.Errorf("%s: the claims reversed decide %+v, and in order %+v", c.name, again, got)
		}
	}
	if got := Of([]contract.Claim{merged(at(5))}); got.Ref != "example/acme#12" || got.Source != contract.SourceForge {
		t.Errorf("the outcome keeps its claim's ref and source: %+v", got)
	}
}

// A run no source has closed is open: never ok, and with no ref, source or
// time made up for it: what was not read is
// unread.
//
// What it costs when this fails: a run that stalled before any close reads
// as finished, and its work item is dropped from what is still owed.
func TestOpenIsNeverOK(t *testing.T) {
	for name, claims := range map[string][]contract.Claim{"no claims": nil, "an empty list": {}} {
		got := Of(claims)
		if got.Kind != contract.KindOpen || !got.Open() || got.Kind == "ok" {
			t.Errorf("%s: %+v, want open", name, got)
		}
		if got != (contract.Outcome{Kind: contract.KindOpen}) {
			t.Errorf("%s: an open run carries nothing else: %+v", name, got)
		}
	}
}
