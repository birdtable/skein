package proofline

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/spec/contract"
)

// The job history proves a tier of a tree by the latest green run on it of a
// command the tier names, of the same command where one is asked. A red run,
// another command's and another tier's prove nothing, and a history that could
// not be read is no proof, saying so (R9).
//
// What it costs when this fails: a push of a tree only a red run touched skips
// its check, or a down Engine is read as a proven tree.
func TestTheJobHistoryProvesATierByItsLatestGreenRun(t *testing.T) {
	t.Parallel()
	const tree = "d94de7d3c1a05b6e8f2a41b7c9d0e3f5a6b7c8d9"
	at := time.Date(2026, 12, 11, 5, 0, 0, 0, time.UTC)
	run := func(minutes, exit int, agent, command string) spec.JobRun {
		s, e := at.Add(time.Duration(minutes)*time.Minute), at.Add(time.Duration(minutes+4)*time.Minute)
		return spec.JobRun{Machine: "box", Job: "tiers", StartedAt: s, QueuedAt: s, EndedAt: &e, Exit: &exit,
			Agent: agent, Command: command, Tree: tree, Proves: "stop"}
	}
	const stop = "npm run gates -- --tier=stop"
	kept := &contract.Kept{}
	for _, r := range []spec.JobRun{run(0, 0, "builder-1", stop), run(10, 0, "builder-2", stop), run(20, 1, "builder-3", stop), run(30, 0, "builder-4", "npm run gates -- --tier=stop --quiet")} {
		if err := kept.KeepJobRun(context.Background(), r, time.Time{}); err != nil {
			t.Fatal(err)
		}
	}
	ask := spec.JobProofAsk{Machine: "box", Tier: "stop", Tree: tree[:7], Command: stop, Since: at.Add(-time.Hour)}
	r, ok, err := ProvenRun(context.Background(), kept, ask)
	if err != nil || !ok || r.Agent != "builder-2" {
		t.Errorf("the same command: %+v %v %v, want builder-2's green run", r, ok, err)
	}
	anyCmd := spec.JobProofAsk{Machine: "box", Tier: "stop", Tree: tree, Since: at.Add(-time.Hour)}
	if r, ok, _ = ProvenRun(context.Background(), kept, anyCmd); !ok || r.Agent != "builder-4" {
		t.Errorf("any command: %+v %v, want builder-4's", r, ok)
	}
	fast := anyCmd
	fast.Tier = "fast"
	if _, ok, _ := ProvenRun(context.Background(), kept, fast); ok {
		t.Error("another tier was proven")
	}
	if _, ok, err := ProvenRun(context.Background(), &contract.Kept{Down: errors.New("skein is not up")}, anyCmd); ok || err == nil {
		t.Errorf("a down Engine: %v %v, want no proof and its error", ok, err)
	}
	if _, ok, err := ProvenRun(context.Background(), nil, anyCmd); ok || err == nil {
		t.Errorf("no history: %v %v, want no proof and an error", ok, err)
	}

	var out strings.Builder
	if code := Tier(context.Background(), &out, kept, anyCmd); code != ending.Code(ending.Done) ||
		out.String() != "tree "+tree+" proven at 2026-12-11T05:34:00Z by builder-4: the stop tier, skein job tiers -- npm run gates -- --tier=stop --quiet exited 0\n" {
		t.Errorf("a proof ended %d, wrote %q", code, out.String())
	}
	out.Reset()
	if code := Tier(context.Background(), &out, kept, fast); code != ending.Code(ending.Failed) || !strings.Contains(out.String(), "holds no green fast run of it since 2026-12-11T04:00:00Z") {
		t.Errorf("no proof ended %d, wrote %q", code, out.String())
	}
	out.Reset()
	if code := Tier(context.Background(), &out, &contract.Kept{Down: errors.New("skein is not up")}, anyCmd); code != ending.Code(ending.Failed) || !strings.Contains(out.String(), "not shown proven: the job history unread: skein is not up") {
		t.Errorf("an unread history ended %d, wrote %q", code, out.String())
	}
}
