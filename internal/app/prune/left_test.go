package prune

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/facts/agentdir"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/step"
	"github.com/birdtable/skein/internal/tooling/fixtures"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// alone is a machine whose registry names no project.
type alone struct{ stopped }

func (alone) Projects(paths.Dirs) ([]Registered, error) { return nil, nil }

// A prune whose step is left while it waits for the fleet's turn lets the
// machine's one prune go, and then deletes nothing, says no folder went and
// marks no prune done.
//
// What it costs when this fails: a prune given up on deletes a folder an
// agent started in since, or says one went that is there; or no prune runs
// again until the Engine starts again, and the disk fills.
func TestAPruneThatWasLeftDeletesNothingAndHoldsNothing(t *testing.T) {
	t.Parallel()
	d := paths.Dirs{State: isolate.TempDir(t), Data: isolate.TempDir(t), Config: isolate.TempDir(t)}
	now := time.Now()
	old := filepath.Join(d.State, "tidy", "agents", "builder", "scratch", "old.md")
	write(t, old, "x", now.Add(-10*24*time.Hour))
	ctx, stop := context.WithCancel(t.Context())
	left := make(chan struct{})
	s := Scheduled{Dirs: d, Roster: fixtures.Roster("tidy"), Registry: alone{}, Every: 24 * time.Hour, OnFloor: time.Hour, Now: now,
		Turn: func(context.Context) (func(), bool) { stop(); <-left; return func() {}, true },
		Plan: func(ctx context.Context, roster string) ([]Item, error) {
			return ForRoster(ctx, Deps{Project: "tidy", Roster: roster, Registry: alone{}, Dirs: d, After: 7 * 24 * time.Hour, Git: fakeGit{},
				Named: func(a string) bool { return a == "builder" }, Now: now,
				Alive: func(context.Context, string, string) (bool, string) { return false, "" }})
		}}
	type end struct {
		gone   []Item
		failed []string
	}
	ended := make(chan end, 1)
	if err := step.Run(ctx, step.Limits{}, func(ctx context.Context) error {
		if _, err := s.Hold(ctx); err != nil {
			t.Error(err)
		}
		gone, failed, _ := s.Prune(ctx)
		ended <- end{gone, failed}
		return nil
	}); !errors.Is(err, step.ErrLeft) {
		t.Fatalf("the prune's step ended %v, want it left", err)
	}
	release, err := agentdir.HoldPrune(d.State)
	if err != nil {
		t.Errorf("the machine's prune is held by one that was left: %v", err)
	} else {
		release()
	}
	close(left)
	e := <-ended
	if _, err := os.Stat(old); err != nil {
		t.Errorf("a prune that was left deleted: %v", err)
	}
	if len(e.gone) != 0 {
		t.Errorf("it says %+v went", e.gone)
	}
	if s.Due() == "" {
		t.Error("it marked a prune done, so the next waits a day")
	}
}
