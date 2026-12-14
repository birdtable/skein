package statusread

import (
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// A worker's cost line is read from its kept rounds: their count over the
// span from the first round's start to now, their CPU as a share of a core
// over that span, a round's mean wall time and steps, the three longest
// named, and its mean bytes allocated. A round whose CPU was unread makes
// the share unread, never a smaller one (R5).
//
// What it costs when this fails: status gives a worker's cost as other than
// what its rounds spent, so a worker over its budget reads as under it.
func TestAWorkersCostIsSaidFromItsRounds(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 14, 14, 10, 0, 0, time.UTC)
	cpu := func(ms float64) *float64 { return &ms }
	round := func(at time.Time, wall float64, c *float64, steps ...spec.EngineRoundStep) spec.EngineRound {
		return spec.EngineRound{At: at, WallMS: wall, CPUMS: c, AllocBytes: 2 << 20, Steps: steps}
	}
	step := func(name string, ms float64) spec.EngineRoundStep { return spec.EngineRoundStep{Step: name, MS: ms} }
	rounds := []spec.EngineRound{
		round(now.Add(-10*time.Minute).Add(200*time.Millisecond), 200, cpu(18000), step("reading", 110), step("feed", 40), step("apply", 30), step("report", 20)),
		round(now.Add(-time.Minute), 220, cpu(18000), step("reading", 130), step("feed", 40), step("apply", 30), step("report", 20)),
	}
	c := CostOf(rounds, now)
	if c == nil || c.Rounds != 2 || c.Over != 10*time.Minute || c.CoreShare == nil {
		t.Fatalf("the cost: %+v", c)
	}
	want := "2 rounds in 10m0s, 6% of a core; a round 210 ms (reading 120, feed 40, apply 30), 2.0 MB allocated"
	if got := c.Said(); got != want {
		t.Errorf("the line:\n got %s\nwant %s", got, want)
	}
	rounds[1].CPUMS = nil
	if got := CostOf(rounds, now); got.CoreShare != nil {
		t.Errorf("a round with its CPU unread still gives a share: %v", *got.CoreShare)
	} else if want := "2 rounds in 10m0s, cpu unread;"; got.Said()[:len(want)] != want {
		t.Errorf("the line with the CPU unread: %s", got.Said())
	}
	if CostOf(nil, now) != nil {
		t.Error("a worker with no rounds has a cost")
	}
	if got := (Worker{}).CostLine(); got != nil {
		t.Errorf("a worker with no cost says %q", got)
	}
}
