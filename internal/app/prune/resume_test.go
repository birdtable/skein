package prune

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/facts/agentdir"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// A prune that was cut goes on ten minutes later, not at the next round, and
// says so. In its fleet's loop's first half hour the day's prune holds back,
// and one the disk waits for does not. The prune's timer comes due with it.
//
// What it costs when this fails: a prune longer than its limit runs all day
// beside the rounds, or a start has every fleet's folders walked while each
// loop reads the most; or a start waits on a full disk for half an hour.
func TestACutPruneAndANewLoopHoldThePruneBack(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	const day = 24 * time.Hour
	for _, c := range []struct {
		name            string
		last, cut, loop time.Duration // how long ago, 0 for never, and for a loop of no age
		every           time.Duration
		below           bool
		asked           time.Duration // how long ago a heavy run began to wait on the disk, 0 for none
		want            string        // in the reason, "" for none due
	}{
		{"cut a minute ago", 25 * time.Hour, time.Minute, 0, day, false, 0, ""},
		{"cut a minute ago, on the floor", 25 * time.Hour, time.Minute, 0, day, true, 0, ""},
		{"cut ten minutes ago", 25 * time.Hour, 10 * time.Minute, 0, day, false, 0, "goes on from what the one cut at 11:50Z walked"},
		{"cut, the first ever", 0, 10 * time.Minute, 0, day, false, 0, "goes on"},
		{"a cut before the last that finished", 25 * time.Hour, 26 * time.Hour, 0, day, false, 0, "prune_every"},
		{"a cut later than now, the clock set back", 25 * time.Hour, -time.Hour, 0, day, false, 0, "prune_every"},
		{"a new loop", 25 * time.Hour, 0, time.Minute, day, false, 0, ""},
		{"a new loop, never pruned", 0, 0, time.Minute, day, false, 0, ""},
		{"a new loop, on the floor", 25 * time.Hour, 0, time.Minute, day, true, 0, "prune_every"},
		{"a new loop, a heavy run waits on the disk", 2 * time.Hour, 0, time.Minute, day, false, time.Minute, "began to wait"},
		{"a loop half an hour old", 25 * time.Hour, 0, 30 * time.Minute, day, false, 0, "prune_every"},
		{"a new loop, a prune every two seconds", time.Minute, 0, 2 * time.Second, 2 * time.Second, false, 0, "prune_every"},
	} {
		d := paths.Dirs{State: isolate.TempDir(t)}
		for _, m := range []struct {
			ago  time.Duration
			mark func(string, time.Time) error
		}{{c.last, agentdir.MarkPruned}, {c.cut, agentdir.MarkCut}} {
			if m.ago != 0 {
				if err := m.mark(d.State, now.Add(-m.ago)); err != nil {
					t.Fatal(err)
				}
			}
		}
		s := Scheduled{Dirs: d, Every: c.every, OnFloor: time.Hour, Below: c.below, Now: now}
		if c.loop != 0 {
			s.Began = now.Add(-c.loop)
		}
		if c.asked != 0 {
			s.JobWait = func(paths.Dirs) (time.Time, error) { return now.Add(-c.asked), nil }
		}
		why := s.Due()
		if (why == "") != (c.want == "") || !strings.Contains(why, c.want) {
			t.Errorf("%s: due %q, want %q", c.name, why, c.want)
		}
		if why != "" {
			continue
		}
		s.Now = s.Next().Add(-time.Second)
		early := s.Due()
		s.Now = s.Now.Add(time.Second)
		if early != "" || s.Due() == "" {
			t.Errorf("%s: at its timer, %s, due %q, and %q a second before", c.name, s.Now, s.Due(), early)
		}
	}
}

// A folder whose walk alone takes a run's whole limit is left out for a week,
// so the next run comes to the folders after it, and is then tried again. One
// the Engine's stop cut had no whole limit and is not left out.
//
// What it costs when this fails: each run walks the one large folder until its
// limit and nothing after it is ever pruned; or a folder is never
// pruned and nobody is told.
func TestAFolderTooLongToWalkIsLeftOutForAWeek(t *testing.T) {
	t.Parallel()
	state, now := isolate.TempDir(t), time.Now()
	large, after := filepath.Join(state, "large"), filepath.Join(state, "after")
	write(t, filepath.Join(large, "f"), "x", now)
	write(t, filepath.Join(after, "f"), "x", now)
	var said []string // what the last run says it left out
	run := func(ctx context.Context, at time.Time, path string) error {
		t.Helper()
		var w Weights
		if err := w.Load(state, at); err != nil {
			t.Fatal(err)
		}
		_, _, err := w.Weigh(ctx, path, false)
		said = w.leftOut()
		if err := w.Save(state, false); err != nil {
			t.Fatal(err)
		}
		return err
	}
	stopped, stop := context.WithCancel(t.Context())
	stop()
	if err := run(stopped, now, large); !errors.Is(err, context.Canceled) {
		t.Fatalf("a walk the stop cut: %v", err)
	}
	if err := run(t.Context(), now, large); err != nil {
		t.Errorf("after a stop cut its walk it was left out: %v", err)
	}
	if err := os.Remove(filepath.Join(large, "f")); err != nil { // its entry changes, so it is walked again
		t.Fatal(err)
	}
	touch(t, large, now.Add(time.Minute))
	limit, end := context.WithDeadline(t.Context(), now.Add(-time.Second))
	defer end()
	if err := run(limit, now, large); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("a walk the limit cut: %v", err)
	}
	if err := run(t.Context(), now.Add(time.Hour), large); err == nil || !strings.Contains(err.Error(), "whole limit") {
		t.Errorf("an hour after its walk took the whole limit: %v, want it left out, saying so", err)
	}
	until := now.Add(keptFor).UTC().Format("2 Jan 15:04Z")
	if len(said) != 1 || !strings.Contains(said[0], large) || !strings.Contains(said[0], until) {
		t.Errorf("the run says %q, want %s named, and until %s", said, large, until)
	}
	if err := run(t.Context(), now.Add(time.Hour), after); err != nil || len(said) != 0 {
		t.Errorf("the folder after it: %v, said %q", err, said)
	}
	if err := run(t.Context(), now.Add(keptFor), large); err != nil {
		t.Errorf("a week on it is not tried again: %v", err)
	}
}

// An agent that starts while its folders are walked keeps them: whether it
// runs is read again before anything goes.
//
// What it costs when this fails: a prune whose walk takes minutes deletes the
// scratch of an agent that started in them (R3).
func TestAnAgentThatStartsDuringTheWalkKeepsItsFolders(t *testing.T) {
	t.Parallel()
	agents, now := isolate.TempDir(t), time.Now()
	write(t, filepath.Join(agents, "builder", "scratch", "old.md"), "x", now.Add(-10*24*time.Hour))
	runs := false
	items, err := Plan(t.Context(), Options{Agents: agents, After: 7 * 24 * time.Hour, Now: now, Git: fakeGit{},
		Named: func(string) bool { return true },
		Live:  func(context.Context, string) (bool, string) { return runs, "" },
		Weigh: func(ctx context.Context, path string, _ bool) (agentdir.Weight, bool, error) {
			runs = true
			w, err := agentdir.Weigh(ctx, path)
			return w, false, err
		}})
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || items[0].Delete || !strings.Contains(items[0].Why, "runs now") {
		t.Errorf("planned %+v, want builder's folder kept, saying it runs now", items)
	}
}

// The Engine's prune takes a folder's size from the walk it makes, the lengths
// of its files, and says it is about; a prune by hand reads the disk the folder
// takes, a file of two names once.
//
// What it costs when this fails: the Engine walks each folder that goes again,
// opening every file of it, in a walk no limit ends. One large folder then
// takes the time its delete needed, at every run, and nothing is ever deleted.
func TestTheEnginesPruneSizesAFolderFromItsWalk(t *testing.T) {
	t.Parallel()
	agents, now := isolate.TempDir(t), time.Now()
	const size = 64 << 10
	one := filepath.Join(agents, "builder", "scratch", "old", "one")
	write(t, one, strings.Repeat("x", size), now.Add(-10*24*time.Hour))
	if err := os.Link(one, filepath.Join(filepath.Dir(one), "two")); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name  string
		weigh Weigher
		about bool
	}{
		{"the Engine's", new(Weights).Weigh, true},
		{"by hand", nil, false},
	} {
		items, err := Plan(t.Context(), Options{Agents: agents, After: 7 * 24 * time.Hour, Now: now, Git: fakeGit{}, Weigh: c.weigh,
			Named: func(string) bool { return true },
			Live:  func(context.Context, string) (bool, string) { return false, "" }})
		if err != nil {
			t.Fatal(err)
		}
		if len(items) != 1 || !items[0].Delete || items[0].About != c.about || items[0].Bytes == 0 || (items[0].Bytes == 2*size) != c.about {
			t.Errorf("%s: %+v, want the folder to go, its size about %v, and two names' lengths only then", c.name, items, c.about)
		}
	}
}
