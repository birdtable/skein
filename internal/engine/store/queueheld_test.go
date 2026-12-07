//go:build cgo

package store

import (
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// A start the Host accepts is held in the Orchestrator's queue, on the
// machine that holds it, and ends done when it is released or withdrawn: a
// row of another agent, action or state is not touched, and an agent with
// no such row is no error.
//
// What it costs when this fails: the Orchestrator sends a start again that a
// Host already holds, or a start that ran is still waiting in its queue.
func TestAHeldStartIsHeldThenDoneInTheQueue(t *testing.T) {
	t.Parallel()
	w := fleetWriter(t)
	ctx := t.Context()
	for _, q := range []spec.Queued{
		{Seq: 1, Action: "start", Agent: "builder-2", State: "waiting"},
		{Seq: 2, Action: "park", Agent: "builder-2", State: "waiting"},
		{Seq: 3, Action: "start", Agent: "hub", State: "waiting"},
		{Seq: 4, Action: "wake", Agent: "hub", State: "sent"},
	} {
		q.Project, q.CreatedAt = "acme", at0(t)
		if err := w.PutQueued(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	states := func() map[int64]string {
		t.Helper()
		got, err := w.Queued(ctx, "acme")
		if err != nil {
			t.Fatal(err)
		}
		out := map[int64]string{}
		for _, q := range got {
			out[q.Seq] = q.State + " " + q.Machine
		}
		return out
	}
	for _, step := range []struct {
		do   func() error
		want map[int64]string
	}{
		{func() error { return w.HoldQueued(ctx, "acme", "builder-2", "box") },
			map[int64]string{1: "held box", 2: "waiting ", 3: "waiting ", 4: "sent "}},
		{func() error { return w.HoldQueued(ctx, "acme", "tidy-agent", "box") },
			map[int64]string{1: "held box", 2: "waiting ", 3: "waiting ", 4: "sent "}},
		{func() error { return w.DoneQueued(ctx, "acme", "hub") },
			map[int64]string{1: "held box", 2: "waiting ", 3: "waiting ", 4: "sent "}},
		{func() error { return w.DoneQueued(ctx, "acme", "builder-2") },
			map[int64]string{2: "waiting ", 3: "waiting ", 4: "sent "}},
	} {
		if err := step.do(); err != nil {
			t.Fatal(err)
		}
		if got := states(); len(got) != len(step.want) || func() bool {
			for k, v := range step.want {
				if got[k] != v {
					return true
				}
			}
			return false
		}() {
			t.Fatalf("the queue reads %v, want %v", got, step.want)
		}
	}
	if err := w.HoldQueued(ctx, "acme", "hub", ""); err == nil {
		t.Error("a held start that names no machine was taken")
	}
}
