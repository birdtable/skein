package prune

import (
	"context"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/domain/guard"
	"github.com/birdtable/skein/internal/domain/guard/contract"
	domainroster "github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/facts/agentdir"
	"github.com/birdtable/skein/internal/jobs"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/plan"
	"github.com/birdtable/skein/internal/tooling/fixtures"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// A start or a job that begins to wait on the disk floor has the Engine
// prune in that round, not at prune_floor_every, and then goes: a fake disk
// whose free space is what the agents' folders leave is filled past the
// floor by old scratch, the round's plan queues the start on the disk, the
// round's prune, due for that wait though the floor's hourly prune ran ten
// minutes ago, deletes the scratch, and the next round's plan starts it. A
// wait the prune already ran for asks for none again. Then old scratch fills
// the disk once more and a run holds its place in the jobs' disk-wait queue,
// as skein job does while it waits, and that wait has the round prune again.
//
// What it costs when this fails: a start or a heavy run waits on a full disk
// for up to an hour with old scratch nobody pruned holding the space, or a
// round walks every agent's folder each minute for one wait.
func TestAWaitOnTheDiskFloorPrunesInItsRoundAndThenGoes(t *testing.T) {
	t.Parallel()
	d := paths.Dirs{State: isolate.TempDir(t), Data: isolate.TempDir(t), Config: isolate.TempDir(t)}
	scratch := filepath.Join(d.State, "tidy", "agents", "builder", "scratch")
	// the volume holds 6 KiB: 4 KiB of scratch leaves 2 KiB free, under a 3 KiB floor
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
	guards := new(guard.Registry)
	guards.MustAdd(guard.NameDisk, disk)
	world := plan.World{Project: "tidy", Observed: map[string]plan.Observed{}, Agents: []plan.Agent{{Name: "lead", Kind: "lead",
		Effective: domainroster.Effective{Project: "tidy", Agent: "lead", Kind: "lead", Priority: 1, Hash: "0123456789ab"}}}}
	round := func(now time.Time) plan.Plan { return plan.Make(t.Context(), world, guards, now) }
	below := func() bool { return disk.Check(t.Context(), contract.Start{}).Refused }
	// the fleet's memory of its starts' waits, kept across rounds as its crew keeps it, nil at the first
	var waits map[string]time.Time
	pruneAt := func(now time.Time, queued []string) []Item {
		t.Helper()
		gone, failed := Scheduled{Dirs: d, Roster: fixtures.Roster("tidy"), Every: 24 * time.Hour, OnFloor: time.Hour, Below: below(), Now: now,
			Queued: queued, Waits: &waits, JobWait: jobs.DiskWaitBegan,
			Plan: func(ctx context.Context, roster string) ([]Item, error) {
				return ForRoster(ctx, Deps{Project: "tidy", Roster: roster, Registry: stopped{}, Dirs: d, After: 7 * 24 * time.Hour, Git: fakeGit{},
					Named: func(a string) bool { return a == "builder" }, Now: now,
					Alive: func(context.Context, string, string) (bool, string) { return false, "" }})
			}}.Run(t.Context())
		if len(failed) != 0 {
			t.Fatalf("the prune failed: %v", failed)
		}
		return gone
	}

	now := time.Now()
	write(t, filepath.Join(scratch, "build.log"), strings.Repeat("x", 4096), now.Add(-10*24*time.Hour))
	// the floor's hourly prune ran ten minutes ago: only the wait makes one due
	if err := agentdir.MarkPruned(d.State, now.Add(-10*time.Minute)); err != nil {
		t.Fatal(err)
	}
	p := round(now)
	if queued := p.OnDiskFloor(); len(queued) != 1 || queued[0] != "lead" {
		t.Fatalf("the start on a full disk: %+v, want it queued on the disk floor", p.Actions)
	}
	if gone := pruneAt(now, nil); len(gone) != 0 {
		t.Fatalf("with no wait asking, the prune ten minutes after the last took %+v", gone)
	}
	if gone := pruneAt(now, p.OnDiskFloor()); len(gone) != 1 || !waits["lead"].Equal(now) {
		t.Fatalf("the prune the wait asked for took %+v, want the old scratch; the waits kept %v", gone, waits)
	}
	// had the start still waited a round later, its wait would not ask again
	if gone := pruneAt(now.Add(time.Minute), p.OnDiskFloor()); len(gone) != 0 || !waits["lead"].Equal(now) {
		t.Errorf("the wait the prune ran for had it prune again: %+v, the waits kept %v", gone, waits)
	}
	p = round(now.Add(time.Minute))
	if len(p.Actions) != 1 || p.Actions[0].Do != plan.Start {
		t.Fatalf("the round after the prune: %+v, want the start through", p.Actions)
	}
	if gone := pruneAt(now.Add(time.Minute), p.OnDiskFloor()); len(gone) != 0 || len(waits) != 0 {
		t.Errorf("the start through: the prune took %+v and the waits kept %v", gone, waits)
	}

	// a job's wait: old scratch fills the disk again, and a run holds a place in the disk-wait queue
	write(t, filepath.Join(scratch, "test.log"), strings.Repeat("x", 4096), now.Add(-10*24*time.Hour))
	if !below() {
		t.Fatal("the second scratch left the disk above its floor")
	}
	dir, err := jobs.Dir(d, jobs.DiskQueue)
	if err != nil {
		t.Fatal(err)
	}
	place, err := jobs.Acquire(t.Context(), jobs.Spec{Dir: dir, Slots: jobs.DiskPlaces,
		Holder: jobs.Holder{Project: "tidy", Agent: "builder", PID: os.Getpid(), Command: "go test ./..."}})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = place.Release() }()
	began, err := jobs.DiskWaitBegan(d)
	if err != nil || !began.After(now) {
		t.Fatalf("the run waiting on the disk began at %v (%v), want after the last prune at %v", began, err, now)
	}
	if gone := pruneAt(time.Now(), nil); len(gone) != 1 {
		t.Fatalf("the prune the job's wait asked for took %+v", gone)
	}
	if below() {
		t.Error("the disk after the prune the job asked for is still below its floor")
	}
}
