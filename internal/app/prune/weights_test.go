package prune

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/facts/agentdir"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/tooling/fixtures"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// counted is a Scheduled over tidy's builder, whose plan weighs through the
// run's Weights and counts each weigh, and a record of why each run ran.
type counted struct {
	s      Scheduled
	weighs int
	why    []string
}

func newWeighed(t *testing.T, d paths.Dirs) *counted {
	t.Helper()
	w := &counted{}
	kept := &Weights{}
	w.s = Scheduled{Dirs: d, Roster: fixtures.Roster("tidy"), Every: 24 * time.Hour, OnFloor: time.Hour, Weights: kept,
		Said: func(why string) { w.why = append(w.why, why) },
		Plan: func(ctx context.Context, roster string) ([]Item, error) {
			return ForRoster(ctx, Deps{Project: "tidy", Roster: roster, Registry: stopped{}, Dirs: d, After: 7 * 24 * time.Hour, Git: fakeGit{},
				Named: func(a string) bool { return a == "builder" }, Now: w.s.Now,
				Alive: func(context.Context, string, string) (bool, string) { return false, "" },
				Weigh: func(ctx context.Context, path string, fresh bool) (agentdir.Weight, bool, error) {
					w.weighs++
					return kept.Weigh(ctx, path, fresh)
				}})
		}}
	return w
}

func (w *counted) run(t *testing.T, at time.Time) []Item {
	t.Helper()
	w.s.Now = at
	gone, failed := w.s.Run(t.Context())
	if len(failed) != 0 {
		t.Fatalf("the prune at %s failed: %v", at, failed)
	}
	return gone
}

// A round with nothing due weighs nothing and says nothing: the day's prune
// ran an hour ago, the disk is over its floor and nothing waits on it. The
// same folders a day on are weighed, and the run says why.
//
// What it costs when this fails: the Engine's worker walks every agent's
// scratch and tmp, every project's, at every round's end, two to four cores
// for as long as it runs, and the fleet's rounds wait behind it.
func TestARoundWithNothingDueWeighsNothing(t *testing.T) {
	t.Parallel()
	d := paths.Dirs{State: isolate.TempDir(t), Data: isolate.TempDir(t), Config: isolate.TempDir(t)}
	now := time.Now()
	write(t, filepath.Join(d.State, "tidy", "agents", "builder", "scratch", "build", "out.log"), "x", now.Add(-time.Hour))
	if err := agentdir.MarkPruned(d.State, now.Add(-time.Hour)); err != nil {
		t.Fatal(err)
	}
	w := newWeighed(t, d)
	if gone := w.run(t, now); gone != nil || w.weighs != 0 || len(w.why) != 0 {
		t.Fatalf("a round with nothing due: weighed %d, said %q, deleted %+v; want nothing", w.weighs, w.why, gone)
	}
	w.run(t, now.Add(25*time.Hour))
	if w.weighs == 0 || len(w.why) != 1 || !strings.Contains(w.why[0], "prune_every") {
		t.Errorf("the day's prune: weighed %d, said %q; want it weighed, saying prune_every passed", w.weighs, w.why)
	}
}

// The Engine's prune keeps each folder's weight for its next run, and walks
// again only a folder whose own entry changed: one unchanged a day on is
// taken from the last run, one with a file added is walked.
//
// What it costs when this fails: every prune walks every folder of every
// project whole, tens of gigabytes and hundreds of thousands of files.
func TestTheEnginesPruneWalksOnlyAFolderThatChanged(t *testing.T) {
	t.Parallel()
	d := paths.Dirs{State: isolate.TempDir(t), Data: isolate.TempDir(t), Config: isolate.TempDir(t)}
	t0 := time.Now()
	scratch := filepath.Join(d.State, "tidy", "agents", "builder", "scratch")
	write(t, filepath.Join(scratch, "clone", "a.go"), "x", t0.Add(-time.Hour))
	write(t, filepath.Join(scratch, "build", "out.log"), "x", t0.Add(-time.Hour))
	w := newWeighed(t, d)
	kept := w.s.Weights
	w.run(t, t0)
	if kept.Walked != 2 || kept.Reused != 0 {
		t.Fatalf("the first prune walked %d and reused %d, want 2 walked", kept.Walked, kept.Reused)
	}
	w.run(t, t0.Add(25*time.Hour))
	if kept.Walked != 0 || kept.Reused != 2 {
		t.Errorf("a day on, nothing changed: walked %d, reused %d; want 0 and 2", kept.Walked, kept.Reused)
	}
	write(t, filepath.Join(scratch, "clone", "b.go"), "x", t0.Add(26*time.Hour))
	touch(t, filepath.Join(scratch, "clone"), t0.Add(26*time.Hour))
	w.run(t, t0.Add(50*time.Hour))
	if kept.Walked != 1 || kept.Reused != 1 {
		t.Errorf("a file added to clone: walked %d, reused %d; want clone walked and build reused", kept.Walked, kept.Reused)
	}
}

// A kept weight never deletes: a folder whose kept weight says it is old
// enough to go is walked fresh first, and one with a file written since,
// deep enough that the folder's own entry did not change, stays.
//
// What it costs when this fails: scratch an agent wrote to this week is
// deleted under it on a weight from days before.
func TestAKeptWeightNeverDeletesAFolderWrittenSince(t *testing.T) {
	t.Parallel()
	d := paths.Dirs{State: isolate.TempDir(t), Data: isolate.TempDir(t), Config: isolate.TempDir(t)}
	t0 := time.Now()
	deep := filepath.Join(d.State, "tidy", "agents", "builder", "scratch", "work", "sub", "notes.md")
	write(t, deep, "x", t0.Add(-3*24*time.Hour))
	w := newWeighed(t, d)
	if gone := w.run(t, t0); len(gone) != 0 {
		t.Fatalf("the first prune deleted %+v, want work kept, touched three days ago", gone)
	}
	// written again four days on: work's own entry and sub's are as they were
	touch(t, deep, t0.Add(4*24*time.Hour))
	gone := w.run(t, t0.Add(5*24*time.Hour))
	if _, err := os.Stat(deep); err != nil || len(gone) != 0 {
		t.Errorf("work, written a day before the prune: deleted %+v (%v), want it kept", gone, err)
	}
}

// A scratch item that can't be walked stays, beside one that goes: what
// could not be read is never deleted (R5).
//
// What it costs when this fails: a folder whose files no walk could read,
// and so no git status, is deleted with whatever it held.
func TestAnItemThatCannotBeWalkedStays(t *testing.T) {
	t.Parallel()
	d := paths.Dirs{State: isolate.TempDir(t), Data: isolate.TempDir(t), Config: isolate.TempDir(t)}
	now := time.Now()
	scratch := filepath.Join(d.State, "tidy", "agents", "builder", "scratch")
	write(t, filepath.Join(scratch, "old.md"), "x", now.Add(-10*24*time.Hour))
	locked := filepath.Join(scratch, "locked")
	write(t, filepath.Join(locked, "inner", "work.md"), "x", now.Add(-10*24*time.Hour))
	if err := os.Chmod(filepath.Join(locked, "inner"), 0o000); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(filepath.Join(locked, "inner"), 0o700) })
	if fi, err := os.Stat(filepath.Join(locked, "inner")); err != nil {
		t.Fatal(err)
	} else if fi.Mode().Perm() != 0 {
		t.Skip("mode bits close no folder on this system, so no item here is one that cannot be walked") //nolint:forbidigo // tests.admission.5: the folder did not keep mode 0, so this system closes none by its mode and there is nothing unread to keep
	}
	items, err := ForRoster(t.Context(), Deps{Project: "tidy", Roster: fixtures.Roster("tidy"), Registry: stopped{}, Dirs: d, After: 7 * 24 * time.Hour, Git: fakeGit{},
		Named: func(a string) bool { return a == "builder" }, Now: now,
		Alive: func(context.Context, string, string) (bool, string) { return false, "" }})
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range items {
		switch filepath.Base(it.Path) {
		case "old.md":
			if !it.Delete {
				t.Errorf("old.md, untouched ten days: kept (%s), want it to go", it.Why)
			}
		case "locked":
			if it.Delete || !strings.Contains(it.Why, "could not be read") {
				t.Errorf("locked, which could not be walked: delete %v (%s), want it kept, saying it could not be read", it.Delete, it.Why)
			}
		}
	}
}

// A prune ended part way, by the round's limit or a restart, keeps what it
// walked: every saveEvery fresh walks are kept as they go, so the next run
// takes them and walks only the rest.
//
// What it costs when this fails: a first prune longer than the round's limit
// is ended each day before it keeps anything, and every prune walks every
// folder whole for good.
func TestAPruneEndedPartWayKeepsWhatItWalked(t *testing.T) {
	t.Parallel()
	state, now := isolate.TempDir(t), time.Now()
	var dirs []string
	for i := range saveEvery + 1 {
		p := filepath.Join(state, "tidy", "agents", "builder", "scratch", fmt.Sprintf("d%03d", i))
		write(t, filepath.Join(p, "f"), "x", now.Add(-time.Hour))
		dirs = append(dirs, p)
	}
	var first Weights
	if err := first.Load(state, now); err != nil {
		t.Fatal(err)
	}
	for _, p := range dirs {
		if _, _, err := first.Weigh(t.Context(), p, false); err != nil {
			t.Fatal(err)
		}
	}
	// ended here: no Save
	var next Weights
	if err := next.Load(state, now.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	for _, p := range dirs {
		if _, _, err := next.Weigh(t.Context(), p, false); err != nil {
			t.Fatal(err)
		}
	}
	if next.Reused != saveEvery || next.Walked != 1 {
		t.Errorf("the run after one ended part way: reused %d, walked %d; want %d reused and 1 walked", next.Reused, next.Walked, saveEvery)
	}
}
