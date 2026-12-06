package apportion

import (
	"fmt"
	"math/rand/v2"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/domain/attribution/contract"
)

// sum is the lines' costs added up, column by column.
func sum(lines []Line) Cost {
	var c [5]int64
	for _, l := range lines {
		for i, v := range l.Cost.columns() {
			c[i] += v
		}
	}
	return costOf(c)
}

// holdsTheStep fails t where s's lines do not sum to step in every column,
// where one is negative, or where work's is not last.
func holdsTheStep(t *testing.T, name string, step Cost, s Split) {
	t.Helper()
	if got := sum(s.Lines); got != step {
		t.Errorf("%s: the lines sum to %+v, want the step's %+v", name, got, step)
	}
	for _, l := range s.Lines {
		for i, v := range l.Cost.columns() {
			if v < 0 {
				t.Errorf("%s: %s's %s is %d, below nothing", name, l.Cause, columnNames()[i], v)
			}
		}
	}
	if n := len(s.Lines); n == 0 || s.Lines[n-1].Cause.Kind != contract.KindWork {
		t.Errorf("%s: work's line is not last: %+v", name, s.Lines)
	}
}

// For any share set, the lines sum to the step exactly, column by column,
// none is negative, each is within one token of its exact share, and each
// is marked apportioned with the basis it was split on.
//
// What it costs when this fails: a step's causes add up to a few tokens
// more or less than the step, and the per-cause totals never reconcile with
// the bill (12.2, step_cost_v).
func TestApportionSumsToStep(t *testing.T) {
	t.Parallel()
	r := rand.New(rand.NewPCG(1688, 12)) //nolint:gosec // a test's share sets, one seed, the same on every run
	for n := range 1000 {
		step := Cost{
			TokensIn: r.Int64N(200_000), TokensOut: r.Int64N(20_000),
			CacheRead: r.Int64N(1_000_000), CacheWrite: r.Int64N(50_000), Ms: r.Int64N(120_000),
		}
		whole := 1 + r.Int64N(1<<20)
		var shares []Share
		left := whole
		for i := range r.IntN(6) {
			w := r.Int64N(left + 1)
			left -= w
			shares = append(shares, Share{Cause: contract.Cause{Kind: contract.KindEngine, Ref: fmt.Sprintf("hook:h%d", i)}, Weight: w})
		}
		s := Apportion(step, whole, shares, BytesShare)
		name := fmt.Sprintf("set %d", n)
		holdsTheStep(t, name, step, s)
		if s.Unread != "" {
			t.Errorf("%s: shares within the whole read as unread: %q", name, s.Unread)
		}
		if len(s.Lines) != len(shares)+1 {
			t.Fatalf("%s: %d lines for %d shares and work", name, len(s.Lines), len(shares))
		}
		weights := make([]int64, 0, len(shares)+1)
		for _, sh := range shares {
			weights = append(weights, sh.Weight)
		}
		weights = append(weights, left)
		for i, l := range s.Lines {
			if l.Method != Apportioned || l.Basis != BytesShare {
				t.Errorf("%s: %s is %q by %q, want apportioned by bytes_share", name, l.Cause, l.Method, l.Basis)
			}
			for c, v := range l.Cost.columns() {
				// exact share is step[c]*w/whole; the line is within 1 of it
				exact := float64(step.columns()[c]) * float64(weights[i]) / float64(whole)
				if d := float64(v) - exact; d <= -1 || d >= 1 {
					t.Errorf("%s: %s's %s is %d, more than a token from its share %.2f", name, l.Cause, columnNames()[c], v, exact)
				}
			}
		}
	}
}

// Thirds of an odd step: three equal shares of 10 tokens are 4, 3 and 3,
// never 3, 3 and 3 (a token lost) nor 4, 4 and 4 by rounding each half up.
func TestApportionGivesTheRemainderOnce(t *testing.T) {
	t.Parallel()
	engine := contract.Cause{Kind: contract.KindEngine, Ref: contract.RefBrief}
	team := contract.Cause{Kind: contract.KindTeam, Ref: "hook:lint"}
	s := Apportion(Cost{TokensIn: 10}, 3, []Share{{engine, 1}, {team, 1}}, BytesShare)
	var got []int64
	for _, l := range s.Lines {
		got = append(got, l.Cost.TokensIn)
	}
	if len(got) != 3 || got[0] != 4 || got[1] != 3 || got[2] != 3 {
		t.Errorf("10 tokens in thirds: %v, want [4 3 3]", got)
	}
}

// Engine and team shares that add up to more than the step's whole are
// capped in their order: work takes nothing, never less, the lines still
// sum to the step, and the excess is named unread.
//
// What it costs when this fails: work goes negative and the engine's line
// is more than the step cost, so a cause is charged tokens nobody spent.
func TestApportionCapped(t *testing.T) {
	t.Parallel()
	brief := contract.Cause{Kind: contract.KindEngine, Ref: contract.RefBrief}
	lint := contract.Cause{Kind: contract.KindTeam, Ref: "hook:lint"}
	step := Cost{TokensIn: 1000, TokensOut: 7, CacheRead: 333, Ms: 90}
	for _, c := range []struct {
		name   string
		whole  int64
		shares []Share
		want   []int64 // each line's TokensIn
		unread string
	}{
		{"shares past the whole", 100, []Share{{brief, 80}, {lint, 50}}, []int64{800, 200, 0}, "30 more than the step's whole 100"},
		{"one share past the whole", 100, []Share{{brief, 250}}, []int64{1000, 0}, "150 more than the step's whole 100"},
		{"a share equal to the whole", 100, []Share{{brief, 100}}, []int64{1000, 0}, ""},
		{"a negative weight is none", 100, []Share{{brief, -5}, {lint, 50}}, []int64{0, 500, 500}, "weight -5 is negative"},
		{"no whole: all of it is past it", 0, []Share{{brief, 10}}, []int64{0, 1000}, "10 more than the step's whole 0"},
	} {
		s := Apportion(step, c.whole, c.shares, BytesShare)
		holdsTheStep(t, c.name, step, s)
		var got []int64
		for _, l := range s.Lines {
			got = append(got, l.Cost.TokensIn)
		}
		if len(got) != len(c.want) {
			t.Fatalf("%s: lines %v, want %v", c.name, got, c.want)
		}
		for i := range got {
			if got[i] != c.want[i] {
				t.Errorf("%s: lines %v, want %v", c.name, got, c.want)
				break
			}
		}
		switch {
		case c.unread == "" && s.Unread != "":
			t.Errorf("%s: unread %q, want none", c.name, s.Unread)
		case c.unread != "" && !strings.Contains(s.Unread, c.unread):
			t.Errorf("%s: unread %q, want it to say %q", c.name, s.Unread, c.unread)
		}
	}
}

// With nothing to split by, the step is work's, exact; with shares of no
// weight, work's line is still apportioned on the basis the shares were.
// A negative column is read as 0 and named.
func TestApportionWithNothingToSplit(t *testing.T) {
	t.Parallel()
	step := Cost{TokensIn: 12, TokensOut: 3}
	s := Apportion(step, 0, nil, BytesShare)
	holdsTheStep(t, "no shares", step, s)
	if len(s.Lines) != 1 || s.Lines[0].Method != Exact || s.Lines[0].Basis != "" {
		t.Errorf("no shares: %+v, want work's line alone, exact, no basis", s.Lines)
	}
	brief := contract.Cause{Kind: contract.KindEngine, Ref: contract.RefBrief}
	s = Apportion(step, 0, []Share{{brief, 0}}, MsShare)
	holdsTheStep(t, "a share of no weight", step, s)
	if w := s.Lines[len(s.Lines)-1]; w.Cost != step || w.Method != Apportioned || w.Basis != MsShare {
		t.Errorf("a share of no weight: work's line %+v, want the whole step, apportioned by ms_share", w)
	}
	s = Apportion(Cost{TokensIn: -4, TokensOut: 9}, 10, []Share{{brief, 5}}, BytesShare)
	holdsTheStep(t, "a negative column", Cost{TokensOut: 9}, s)
	if !strings.Contains(s.Unread, "tokens_in is -4, read as 0") {
		t.Errorf("a negative column: unread %q, want it named", s.Unread)
	}
}
