package rangekey

import (
	"strings"
	"testing"
)

// A roster asking for a newer skein is refused, naming the range and the running version; one
// the running skein is inside passes (#1749).
func TestARangeThatExcludesTheRunningSkeinIsRefused(t *testing.T) {
	t.Parallel()
	f := Check(">=9.0", "v0.14.2")
	if !f.Refuses() || f.Outcome != Refused {
		t.Fatalf(">=9.0 at v0.14.2: outcome %d, want Refused", f.Outcome)
	}
	for _, want := range []string{`">=9.0"`, "v0.14.2"} {
		if !strings.Contains(f.Text, want) {
			t.Errorf("the refusal %q does not name %s", f.Text, want)
		}
	}
	if f := Check(">=0.4", "v0.14.2"); f.Refuses() || f.Outcome != Holds || f.Text != "" {
		t.Errorf(">=0.4 at v0.14.2: %+v, want Holds with no text", f)
	}
}

// Every operator, at each side of its bound: a wrong operator reds a row.
func TestEachOperatorHoldsOnlyItsSide(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		rng, running string
		want         Outcome
	}{
		{">=0.14", "v0.14.0", Holds},
		{">=0.14", "v0.13.9", Refused},
		{">0.14", "v0.14.0", Refused},
		{">0.14", "v0.14.1", Holds},
		{"<=0.14", "v0.14.0", Holds},
		{"<=0.14", "v0.14.1", Refused},
		{"<1.0", "v0.99.9", Holds},
		{"<1.0", "v1.0.0", Refused},
		{"=0.14.2", "v0.14.2", Holds},
		{"=0.14.2", "v0.14.3", Refused},
		{">=0.14.3", "v0.14.2", Refused},
		{">=0.14, <1.0", "v0.14.2", Holds},
		{">=0.14, <1.0", "v1.2.0", Refused},
		{">= 0.4 < 1.0", "v0.14.2", Holds},
		{"v0.4", "v0.14.2", Holds},
		// a bare version is the least release, so every roster written before ranges passes
		{"0.1", "v0.14.2", Holds},
		{"0.16", "v0.14.2", Refused},
		// a test tag's suffix decides nothing
		{">=0.14", "v0.14.2-ci-test", Holds},
	} {
		if got := Check(c.rng, c.running).Outcome; got != c.want {
			t.Errorf("Check(%q, %q) = %d, want %d", c.rng, c.running, got, c.want)
		}
	}
}

// An unparsable range is a finding, not a refusal, and names what to write; an absent one passes.
func TestAnUnparsableRangeIsAFindingAndAnAbsentOnePasses(t *testing.T) {
	t.Parallel()
	for _, rng := range []string{"latest", ">=", "0", "0.x", ">=0.4.1.2", "~0.4", ">=-1.0"} {
		f := Check(rng, "v0.14.2")
		if f.Outcome != Unparsable || f.Refuses() || !strings.Contains(f.Text, `"0.14"`) {
			t.Errorf("Check(%q): %+v, want Unparsable naming what to write", rng, f)
		}
	}
	if f := Check("  ", "v0.14.2"); f.Outcome != Absent || f.Refuses() || f.Text != "" {
		t.Errorf("an absent range: %+v, want Absent", f)
	}
}

// A build no tag reaches has no release number: the range is not compared, and that is said,
// never passed as Holds (R5).
func TestABuildWithNoReleaseNumberIsUnread(t *testing.T) {
	t.Parallel()
	for _, running := range []string{"v0.0.0-4f891e86", "", "dev"} {
		f := Check(">=9.0", running)
		if f.Outcome != Unread || f.Refuses() || !strings.Contains(f.Text, "not compared") {
			t.Errorf("Check(>=9.0, %q): %+v, want Unread, said", running, f)
		}
	}
}
