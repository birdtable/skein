package prune

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/app/beside"
	"github.com/birdtable/skein/internal/facts/agentdir"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/tooling/fixtures"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// round is a fleet worker's round's part of the Engine's prune, as
// pruneRound makes it: the look (Due), the machine's prune held (Hold), and
// the walk handed to bg (Prune). It answers whether it started one.
func round(ctx context.Context, s Scheduled, bg *beside.Runner, bound time.Duration) bool {
	if s.Due() == "" {
		return false
	}
	release, err := s.Hold(ctx)
	if err != nil {
		return false
	}
	if !bg.Start(ctx, "prune", bound, func(ctx context.Context) (string, error) {
		defer release()
		_, failed := s.Prune(ctx)
		if len(failed) != 0 {
			return "", errors.New(failed[0])
		}
		return "", ctx.Err()
	}) {
		release()
		return false
	}
	return true
}

// A slow prune leaves the round's time unchanged: the round looks, holds
// the machine's prune and hands the walk off, and is done while the walk
// still runs. The mark is written when the walk ends, not when it starts;
// while it runs no other round starts a second, and one cut at its bound
// writes no mark, so the next round prunes again.
//
// What it costs when this fails: on 14 Dec the day's cold prune walked
// about 15.6k entries in the round, passed round_limit, and the watchdog
// ended the fleet's worker; while it ran the fleet's round did nothing else.
func TestASlowPruneLeavesTheRoundsTimeUnchanged(t *testing.T) {
	t.Parallel()
	d := paths.Dirs{State: isolate.TempDir(t), Cache: isolate.TempDir(t)}
	walking, walked := make(chan struct{}, 2), make(chan struct{})
	s := Scheduled{Dirs: d, Roster: fixtures.Roster("tidy"), Every: 24 * time.Hour, OnFloor: time.Hour, Now: time.Now(),
		Plan: func(ctx context.Context, _ string) ([]Item, error) {
			walking <- struct{}{}
			select {
			case <-walked:
			case <-ctx.Done():
			}
			return nil, ctx.Err()
		}}
	bg := beside.New(t.Context(), d, "tidy", time.Now, nil)
	// the walk blocks until walked, closed only below: the round returning
	// at all, the walk still kept as running, is the round not waiting on it
	if !round(context.Background(), s, bg, time.Minute) {
		t.Fatal("a due prune did not start")
	}
	<-walking
	if ps, err := beside.Kept(d, "tidy"); err != nil || len(ps) != 1 || !ps[0].Running() {
		t.Fatalf("the kept piece once the round returned: %+v, %v; want prune running", ps, err)
	}
	if last, err := agentdir.LastPruned(d.State); err != nil || !last.IsZero() {
		t.Fatalf("the mark while the walk runs: %v, %v; want none until it ends", last, err)
	}
	if round(context.Background(), s, beside.New(t.Context(), paths.Dirs{Cache: isolate.TempDir(t)}, "shop", time.Now, nil), time.Minute) {
		t.Fatal("another fleet's round started a second prune while one ran")
	}
	close(walked)
	bg.Wait()
	if last, err := agentdir.LastPruned(d.State); err != nil || !last.Equal(s.Now) {
		t.Fatalf("the mark once the walk ended: %v, %v; want %v", last, err, s.Now)
	}
	if round(context.Background(), s, bg, time.Minute) {
		t.Fatal("a prune ran again within prune_every")
	}

	cut := Scheduled{Dirs: paths.Dirs{State: isolate.TempDir(t), Cache: d.Cache}, Roster: s.Roster, Every: s.Every, OnFloor: s.OnFloor, Now: s.Now,
		Plan: func(ctx context.Context, _ string) ([]Item, error) {
			walking <- struct{}{}
			<-ctx.Done()
			return nil, ctx.Err()
		}}
	if !round(context.Background(), cut, bg, 20*time.Millisecond) {
		t.Fatal("a due prune did not start")
	}
	bg.Wait() // the bound may pass before the walk begins, so nothing waits for it to
	if last, err := agentdir.LastPruned(cut.Dirs.State); err != nil || !last.IsZero() {
		t.Fatalf("the mark after a prune cut at its bound: %v, %v; want none, so the next round prunes again", last, err)
	}
	if ps, err := beside.Kept(d, "tidy"); err != nil || len(ps) != 1 || !ps[0].Cut {
		t.Fatalf("the kept piece: %+v, %v; want prune cut at its bound", ps, err)
	}
}
