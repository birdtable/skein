package cmd

import (
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/plan"
)

// A plan's queue line gives a place counted from 1, and a start with no
// place yet (its check waits for the Engine) says "queued" with no place.
//
// What it costs when this fails: a dry run of up says "queued 0th", a place
// no queue has.
func TestAQueuedLineHasNoZerothPlace(t *testing.T) { //nolint:paralleltest // serial: capture swaps the console
	p := plan.Plan{Project: "acme", Actions: []plan.Action{
		{Do: plan.Wait, Agent: "hub", Reason: "its start is checked once the Engine answers, which --apply starts first"},
		{Do: plan.Queued, Agent: "builder-2", Position: 1, Reason: "cap 1 reached"},
	}}
	said, _ := capture(t, func() int { printPlan(p); return 0 })
	if strings.Contains(said, "0th") || !strings.Contains(said, "queued       hub") || !strings.Contains(said, "queued 1st") {
		t.Errorf("the queue's lines:\n%s", said)
	}
	if second := (plan.Action{Do: plan.Queued, Position: 2}).QueuedAt(); second != "queued 2nd" {
		t.Errorf("the second place: %q", second)
	}
}
