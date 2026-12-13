package cmd

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/app/agentrows"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/spec/contract"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// skein proven --tier reads this machine's job history: a green run of the
// tier on the tree ends 0 naming who and when, none ends failed, and so does a
// history that can't be read.
//
// What it costs when this fails: a hook that asks skein proven --tier before
// its tier runs it on every push of a proven tree, or skips it on a down
// Engine.
func TestProvenTierReadsTheJobHistory(t *testing.T) { //nolint:paralleltest // serial: it swaps EngineJobHistory
	const tree = "d94de7d3c1a05b6e8f2a41b7c9d0e3f5a6b7c8d9"
	kept := &contract.Kept{}
	at := time.Now().Add(-2 * time.Hour).UTC().Truncate(time.Second)
	end, zero := at.Add(time.Hour), 0
	if err := kept.KeepJobRun(t.Context(), spec.JobRun{Machine: agentrows.Machine(), Job: "tiers", QueuedAt: at, StartedAt: at, EndedAt: &end,
		Exit: &zero, Agent: "builder-2", Command: "npm run gates -- --tier=stop", Tree: tree, Proves: "stop"}, time.Time{}); err != nil {
		t.Fatal(err)
	}
	swap(t, &EngineJobHistory, func(string) spec.JobHistory { return kept })
	d := paths.Dirs{State: isolate.TempDir(t)}
	out, code := capture(t, func() int { return ProvenTier(d, tree[:12], "stop") })
	if code != 0 || !strings.Contains(out, "by builder-2: the stop tier, skein job tiers -- npm run gates -- --tier=stop exited 0") {
		t.Errorf("a proven tree: exit %d, %q", code, out)
	}
	out, code = capture(t, func() int { return ProvenTier(d, tree, "fast") })
	if code != ending.Code(ending.Failed) || !strings.Contains(out, "holds no green fast run of it") {
		t.Errorf("another tier: exit %d, %q", code, out)
	}
	swap(t, &EngineJobHistory, func(string) spec.JobHistory { return &contract.Kept{Down: errors.New("skein is not up")} })
	out, code = capture(t, func() int { return ProvenTier(d, tree, "stop") })
	if code != ending.Code(ending.Failed) || !strings.Contains(out, "the job history unread: skein is not up") {
		t.Errorf("a down Engine: exit %d, %q", code, out)
	}
}
