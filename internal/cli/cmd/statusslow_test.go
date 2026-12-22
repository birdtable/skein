package cmd

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/facts/derived"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// noContexts is engineReads whose read of the transcripts gives no answer.
type noContexts struct{ engineReads }

func (noContexts) Contexts(context.Context, spec.ContextsAsk) ([]spec.ContextReading, error) {
	return nil, errors.New("no answer within 2s")
}

// A round that read no context still keeps its reading: status answers from
// it, each context unread and the line that says why.
//
// What it costs when this fails: one slow transcript leaves the Engine with no
// new reading, and every status reads the fleet itself on the machine that
// was too busy to read it.
func TestAnUnreadContextKeepsTheRoundsReading(t *testing.T) { //nolint:paralleltest // serial: it swaps EngineReads, EngineReadings and con.DryRun()
	p := newProject(t, parkRoster)
	p.worktree(t, "builder")
	t.Cleanup(derived.Register())
	swap(t, &EngineReads, func(string) spec.EngineReads { return noContexts{} })
	readings := &keptReadings{}
	swap(t, &EngineReadings, func(string) ReadingRows { return readings })
	dryRun(t, false)
	var worker atomic.Bool
	keptRound(t, p, &worker)
	r, line, code := readStatusKept(context.Background(), envDirs(t), p.file)
	if code != 0 || r.Reading == nil {
		t.Fatalf("status took no reading of the Engine's: exit %d, %v", code, line)
	}
	if !slices.ContainsFunc(r.Unread, func(u string) bool { return strings.HasPrefix(u, contextsUnreadPrefix) }) {
		t.Errorf("the reading says nothing of the contexts it did not read: %q", r.Unread)
	}
	for _, a := range r.Agents {
		if a.Context != nil {
			t.Errorf("%s's unread context reads %d", a.Name, *a.Context)
		}
	}
}

// hungHooks is armReads whose git never says where hooks run from.
type hungHooks struct{ armReads }

func (hungHooks) PointsArmed(ctx context.Context, _ string) (bool, string, error) {
	<-ctx.Done()
	return false, "", ctx.Err()
}

// A git check beside the Engine's reading that does not answer in time is
// cut off and said unread.
//
// What it costs when this fails: status waits on git for as long as a full
// processor takes; or a clone nobody checked reads as one whose pushes run
// the armed hooks.
func TestAGitCheckCutOffIsUnreadNeverArmed(t *testing.T) { //nolint:paralleltest // serial: it swaps spec.Wired's reads and keptGitWithin
	p := newProject(t, parkRoster)
	p.mainClone(t)
	t.Cleanup(spec.Wired.SetHookReads(hungHooks{}))
	swap(t, &keptGitWithin, 200*time.Millisecond)
	f, code := load(envDirs(t), p.file)
	if f == nil {
		t.Fatal(code)
	}
	var r StatusReport
	markKeptGit(context.Background(), envDirs(t), f, &r)
	want := "whether each clone's pushes run the armed hooks: git did not answer within 200ms"
	if !slices.Contains(r.Unread, want) || len(r.Unarmed) != 0 {
		t.Errorf("unread %q, unarmed %q; want %q and no clone named", r.Unread, r.Unarmed, want)
	}
}
