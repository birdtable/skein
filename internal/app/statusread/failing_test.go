package statusread

import (
	"slices"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// The failing run is the rounds that failed at the end of what the worker
// kept, from the first of them, with the last one's reason; a round that
// ran ends it, and status says it in one line, "at least" where the run is
// as long as what a worker keeps.
//
// What it costs when this fails: a fleet whose every round fails shows a
// cost line and nothing else, and its operator reads it as working.
func TestStatusSaysTheRoundsFailWithTheLastReason(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 12, 15, 14, 0, 0, 0, time.UTC)
	round := func(minute int, failed string) spec.EngineRound {
		return spec.EngineRound{At: at.Add(time.Duration(minute) * time.Minute), Failed: failed}
	}
	if f := FailingOf([]spec.EngineRound{round(0, "nothing can be planned: a"), round(1, "")}); f != nil {
		t.Errorf("a last round that ran reads failing: %+v", f)
	}
	f := FailingOf([]spec.EngineRound{round(0, "x"), round(1, ""), round(2, "nothing can be planned: a"), round(3, "nothing can be planned: b")})
	if f == nil || f.Rounds != 2 || !f.Since.Equal(at.Add(2*time.Minute)) || f.Reason != "nothing can be planned: b" {
		t.Fatalf("failing: %+v", f)
	}
	for _, c := range []struct {
		f    *Failing
		kept int
		want []string
	}{
		{nil, 20, nil},
		{f, 20, []string{"the fleet's rounds fail: the last 2, since 2026-12-15T14:02:00Z: nothing can be planned: b"}},
		{&Failing{Rounds: 1, Since: at, Reason: "r"}, 20, []string{"the fleet's rounds fail: the last one, since 2026-12-15T14:00:00Z: r"}},
		{&Failing{Rounds: 20, Since: at, Reason: "r"}, 20, []string{"the fleet's rounds fail: at least the last 20, since 2026-12-15T14:00:00Z: r"}},
	} {
		if got := (Worker{Failing: c.f}).FailingLine(c.kept); !slices.Equal(got, c.want) {
			t.Errorf("%+v: %q, want %q", c.f, got, c.want)
		}
	}
}
