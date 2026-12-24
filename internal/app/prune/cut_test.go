package prune

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/facts/agentdir"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/step"
	"github.com/birdtable/skein/internal/tooling/fixtures"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// limited is a Scheduled over tidy's builder whose runs each end at a limit
// counted in files walked, not in time: the walk that reaches it ends the
// walk's context, as nine tenths of engine.round_limit do.
type limited struct {
	s Scheduled
	// limit is the files one run walks before the walk's context ends.
	limit int
	// walked are the files this run walked, and past the folders it began to
	// weigh once that had ended.
	walked, past int
	// onPast, when not nil, is what such a weigh does first, and atLimit what
	// is done as the limit comes.
	onPast, atLimit func()
	cancel          context.CancelFunc
}

func newLimited(t *testing.T, d paths.Dirs, limit int, runs bool) *limited {
	t.Helper()
	l := &limited{limit: limit}
	kept := &Weights{}
	l.s = Scheduled{Dirs: d, Roster: fixtures.Roster("tidy"), Registry: alone{}, Every: 24 * time.Hour, OnFloor: time.Hour, Weights: kept,
		Walk: func(ctx context.Context) (context.Context, context.CancelFunc) {
			ctx, l.cancel = context.WithCancel(ctx)
			return ctx, l.cancel
		},
		Plan: func(ctx context.Context, roster string) ([]Item, error) {
			return ForRoster(ctx, Deps{Project: "tidy", Roster: roster, Registry: alone{}, Dirs: d, After: 7 * 24 * time.Hour, Git: fakeGit{},
				Named: func(a string) bool { return a == "builder" }, Now: l.s.Now,
				Alive: func(ctx context.Context, _, _ string) (bool, string) {
					if ctx.Err() != nil {
						return false, "its processes were not read: " + ctx.Err().Error()
					}
					return runs, ""
				},
				Weigh: func(ctx context.Context, path string, fresh bool) (agentdir.Weight, bool, error) {
					if ctx.Err() != nil {
						l.past++
						if l.onPast != nil {
							l.onPast()
						}
					}
					w, reused, err := kept.Weigh(ctx, path, fresh)
					if err == nil && !reused {
						l.walked += files(t, path)
					}
					if l.walked >= l.limit {
						if l.atLimit != nil {
							l.atLimit()
						}
						l.cancel()
					}
					return w, reused, err
				}})
		}}
	return l
}

// prune is one round's prune at at, under ctx and the limit.
func (l *limited) prune(ctx context.Context, at time.Time) {
	l.walked, l.past, l.s.Now = 0, 0, at
	l.s.Run(ctx)
}

// files is how many files path holds.
func files(t *testing.T, path string) int {
	t.Helper()
	n := 0
	if err := filepath.WalkDir(path, func(_ string, e fs.DirEntry, err error) error {
		if err == nil && !e.IsDir() {
			n++
		}
		return err
	}); err != nil {
		t.Error(err)
	}
	return n
}

// tenFolders is builder's folder in d's state, its scratch ten folders of a
// file each, written age before now.
func tenFolders(t *testing.T, d paths.Dirs, now time.Time, age time.Duration) string {
	t.Helper()
	dir := filepath.Join(d.State, "tidy", "agents", "builder")
	for i := range 10 {
		write(t, filepath.Join(dir, "scratch", fmt.Sprintf("d%d", i), "f"), "x", now.Add(-age))
	}
	return dir
}

// A prune whose walk outlasts its limit goes on from what it walked and ends
// after a few runs, whether its agent is off or runs, and where the agent's
// own folder is written in between two runs, as skein writes a running
// agent's wake file and settings. What goes is walked fresh by every run, so
// each deletes what it judged before its walk was cut.
//
// What it costs when this fails: no run writes the mark, so each round finds
// the prune due and walks the same folders again, and old scratch longer to
// walk than the limit is never deleted. On a Mac with 45 agents
// that was over a third of the Engine's CPU.
func TestAPruneLongerThanItsLimitEndsAfterAFewRuns(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name          string
		runs, written bool
		age           time.Duration
	}{
		{"an agent that is off", false, false, time.Hour},
		{"an agent that is off, its folders old enough to go", false, false, 10 * 24 * time.Hour},
		{"an agent that runs", true, false, time.Hour},
		{"an agent that runs, its folder written in", true, true, time.Hour},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			d := paths.Dirs{State: isolate.TempDir(t), Data: isolate.TempDir(t), Config: isolate.TempDir(t)}
			at := time.Now()
			dir := tenFolders(t, d, at, c.age)
			l := newLimited(t, d, 8, c.runs)
			const most = 6
			var walked []int
			for range most {
				l.prune(t.Context(), at)
				walked = append(walked, l.walked)
				// the mark, not Due: a prune held back for a while is not done
				if done, err := agentdir.LastPruned(d.State); err != nil {
					t.Fatal(err)
				} else if !done.IsZero() {
					left, err := agentdir.List(filepath.Join(dir, "scratch"))
					if goes := c.age > 7*24*time.Hour; err != nil || (len(left) == 0) != goes {
						t.Errorf("done, with %d folders left (%v), want them gone %v", len(left), err, goes)
					}
					return
				}
				at = at.Add(15 * time.Minute)
				if c.written {
					write(t, filepath.Join(dir, "wake"), "x", at)
					touch(t, dir, at)
				}
			}
			t.Errorf("%d runs and none marked the prune done; each run walked, in files: %v, of 10 in its scratch", most, walked)
		})
	}
}

// A prune whose limit has come weighs no further folder.
//
// What it costs when this fails: the limit ends nothing, and the walk runs on
// for as long as the folders take.
func TestAPruneWeighsNothingPastItsLimit(t *testing.T) {
	t.Parallel()
	d := paths.Dirs{State: isolate.TempDir(t), Data: isolate.TempDir(t), Config: isolate.TempDir(t)}
	now := time.Now()
	tenFolders(t, d, now, time.Hour)
	l := newLimited(t, d, 3, false)
	l.prune(t.Context(), now)
	if l.past != 0 {
		t.Errorf("weighed %d folders after its limit had come, want none", l.past)
	}
}

// A prune the Engine's stop cuts keeps what it walked, however few folders,
// and ends inside the time the stop gives it.
//
// What it costs when this fails: each Engine that starts walks every folder
// from the first again, and each stop waits out its whole grace and leaves the
// fleet's loop behind.
func TestAPruneCutByTheEnginesStopKeepsWhatItWalked(t *testing.T) {
	t.Parallel()
	d := paths.Dirs{State: isolate.TempDir(t), Data: isolate.TempDir(t), Config: isolate.TempDir(t)}
	now := time.Now()
	tenFolders(t, d, now, time.Hour)
	l := newLimited(t, d, 3, false)
	left := make(chan struct{})
	l.onPast = func() { <-left } // a folder too large to walk in the grace
	ended := make(chan struct{})
	stopped, stop := context.WithCancel(t.Context())
	l.atLimit = stop
	err := step.Run(stopped, step.Limits{Grace: 5 * time.Second}, func(ctx context.Context) error {
		defer close(ended)
		l.prune(ctx, now)
		return nil
	})
	close(left)
	<-ended
	if errors.Is(err, step.ErrLeft) {
		t.Errorf("the prune's loop was left behind: %v", err)
	}
	kept, err := agentdir.LoadWeights(d.State)
	if err != nil || len(kept) < 3 {
		t.Errorf("kept the weights of %d folders (%v), want the 3 it walked before the stop", len(kept), err)
	}
}
