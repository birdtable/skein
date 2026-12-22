package worker

import (
	"testing"
	"time"

	"github.com/birdtable/go-proc/proc"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// The worker's command allows breakaway, so a session host it starts can leave
// the worker's job and outlive the worker's call and skein down on Windows; and
// it sets no Limits, which go-proc refuses beside AllowBreakaway.
//
// What it costs when this fails: every agent session dies when the worker ends,
// the bug go-proc v0.42.0's breakaway was taken to remove, or the worker's own
// run is refused on Windows for a Limit it did not need.
func TestTheWorkersCommandAllowsBreakawayAndSetsNoLimits(t *testing.T) {
	t.Parallel()
	c := pool{spec.Workers{
		Program: "/x/worker",
		Args:    func(spec.Fleet) []string { return []string{"a"} },
		Env:     func(spec.Fleet) []string { return nil },
		Grace:   10 * time.Second,
	}}
	cmd := c.workerCmd(spec.Fleet{Name: "a", File: "/srv/a/skein.toml"}, nil)
	if !cmd.AllowBreakaway {
		t.Error("the worker's Cmd does not allow breakaway: a session host it starts would die with the worker on Windows")
	}
	if cmd.Limits != (proc.Limits{}) {
		t.Errorf("the worker's Cmd sets Limits %+v, which go-proc refuses beside AllowBreakaway", cmd.Limits)
	}
	if cmd.Priority != proc.PriorityLow {
		t.Errorf("the worker's Cmd priority is %v, not the low class its background intake runs at", cmd.Priority)
	}
}
