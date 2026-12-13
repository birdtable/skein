package jobtake

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/spec/contract"
)

// provenTree is the tree the proof tests run on.
const provenTree = "d94de7d3c1a05b6e8f2a41b7c9d0e3f5a6b7c8d9"

// A second run of a proving command on a tree the job history holds its
// proof of is not made, and says when and by whom it was proven. Another
// command, another tree, --again, a command that proves nothing, a worktree
// that is not clean or not read, and a history that can't be read each let
// the run go ahead, the last three saying why.
//
// What it costs when this fails: the same green tier runs again and again on
// one tree (88 repeats in one night), or a down Engine holds every proving
// run.
func TestASecondRunOfAProvenTreeIsNotMade(t *testing.T) {
	t.Parallel()
	const stop = "npm run gates -- --tier=stop"
	kept := &contract.Kept{}
	at := time.Now().Add(-2 * time.Hour).UTC().Truncate(time.Second)
	end, zero := at.Add(time.Hour), 0
	if err := kept.KeepJobRun(t.Context(), spec.JobRun{Machine: "box", Job: "tiers", QueuedAt: at, StartedAt: at, EndedAt: &end, Exit: &zero,
		Agent: "builder-2", Command: stop, Tree: provenTree, Proves: "stop"}, time.Time{}); err != nil {
		t.Fatal(err)
	}
	clean := func(tree string) TreeAt {
		return func(context.Context, string) (string, string, error) { return tree, "", nil }
	}
	for _, c := range []struct {
		name, command, tier string
		h                   spec.JobHistory
		tree                TreeAt
		again, skip         bool
		say                 string
	}{
		{"proven", stop, "stop", kept, clean(provenTree), false, true, "tree " + provenTree + " proven at "},
		{"--again", stop, "stop", kept, clean(provenTree), true, false, ""},
		{"proves nothing", stop, "", kept, clean(provenTree), false, false, ""},
		{"another command", stop + " --quiet", "stop", kept, clean(provenTree), false, false, ""},
		{"another tree", stop, "stop", kept, clean("e94de7d3c1a05b6e8f2a41b7c9d0e3f5a6b7c8d9"), false, false, ""},
		{"not clean", stop, "stop", kept, func(context.Context, string) (string, string, error) {
			return "", "2 paths are changed or untracked", nil
		},
			false, false, "proves no stop tier: 2 paths are changed or untracked"},
		{"not read", stop, "stop", kept, func(context.Context, string) (string, string, error) {
			return "", "", errors.New("not a git repository")
		},
			false, false, "proves no stop tier: its worktree was not read: not a git repository"},
		{"history down", stop, "stop", &contract.Kept{Down: errors.New("skein is not up")}, clean(provenTree), false, false,
			"the job history was not read, so this stop run goes ahead: skein is not up"},
	} {
		var said strings.Builder
		tell := func(f string, a ...any) { fmt.Fprintf(&said, f, a...) }
		tk := Ask(paths.Dirs{}, "acme", "builder-3", "tiers", c.command).Keeping(History{Runs: c.h, Machine: "box", Tree: c.tree})
		got := tk.Proven(t.Context(), c.tier, c.again, tell)
		if got != c.skip || !strings.Contains(said.String(), c.say) || (c.say == "" && said.Len() > 0) {
			t.Errorf("%s: skipped %v, said %q, want %v and %q", c.name, got, said.String(), c.skip, c.say)
		}
		if c.skip && !strings.Contains(said.String(), "by builder-2: this command exited 0 on it, the stop tier. Not run again; skein job --again tiers") {
			t.Errorf("%s: said %q, want who proved it and --again", c.name, said.String())
		}
		if !c.skip && c.tier != "" && (tk.tier != c.tier) {
			t.Errorf("%s: a run that goes ahead keeps tier %q, want %q", c.name, tk.tier, c.tier)
		}
	}
}
