package prune

import (
	"context"
	"math"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/domain/guard"
	"github.com/birdtable/skein/internal/domain/guard/contract"
	"github.com/birdtable/skein/internal/facts/agentdir"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/fixtures"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// A start that waits on the disk floor is let through by the prune it
// triggers: a fake disk whose free space is what its agents' folders leave
// is filled past the floor by old scratch, the disk guard refuses the start,
// the Engine's prune, due on the floor, deletes the scratch, and the same
// start then passes the guard.
//
// What it costs when this fails: a long run ends at the disk floor, every
// start refused, with old scratch nobody pruned holding the space.
func TestAStartOnTheDiskFloorStartsOnceThePruneFreesSpace(t *testing.T) {
	t.Parallel()
	d := paths.Dirs{State: isolate.TempDir(t), Data: isolate.TempDir(t), Config: isolate.TempDir(t)}
	now := time.Now().Truncate(time.Second)
	write(t, filepath.Join(d.State, "tidy", "agents", "builder", "scratch", "build.log"), strings.Repeat("x", 4096), now.Add(-10*24*time.Hour))
	// the volume holds 6 KiB: the scratch leaves 2 KiB free, under a 3 KiB floor
	const capacity, floor = 6 << 10, 3 << 10
	disk := guard.Disk{Limits: &spec.DiskLimits{Available: spec.Size{Text: "3K", Bytes: floor, OK: true}},
		Read: func() spec.DiskReading {
			w, err := agentdir.Size(filepath.Join(d.State, "tidy"), math.MaxInt)
			if err != nil {
				return spec.DiskReading{Path: d.State, Unread: err.Error()}
			}
			free := int64(capacity) - w.Bytes
			return spec.DiskReading{Path: d.State, Free: &free}
		}}
	start := func() contract.Verdict { return disk.Check(t.Context(), contract.Start{}) }
	if v := start(); !v.Refused {
		t.Fatalf("a start with old scratch filling the disk: %+v, want refused on the floor", v)
	}
	s := Scheduled{Dirs: d, Roster: fixtures.Roster("tidy"), Every: 24 * time.Hour, OnFloor: time.Hour, Below: start().Refused, Now: now,
		Plan: func(ctx context.Context, roster string) ([]Item, error) {
			return ForRoster(ctx, Deps{Project: "tidy", Roster: roster, Registry: stopped{}, Dirs: d, After: 7 * 24 * time.Hour, Git: fakeGit{},
				Named: func(a string) bool { return a == "builder" }, Now: now,
				Alive: func(context.Context, string, string) (bool, string) { return false, "" }})
		}}
	// the day's prune ran two hours ago, so only the floor makes this one due
	if err := agentdir.MarkPruned(d.State, now.Add(-2*time.Hour)); err != nil {
		t.Fatal(err)
	}
	gone, failed := s.Run(t.Context())
	if len(failed) != 0 || len(gone) != 1 {
		t.Fatalf("the prune on the floor took %+v, failed %v", gone, failed)
	}
	if v := start(); v.Refused || v.Unread {
		t.Errorf("the start after the prune: %+v, want it through", v)
	}
}
