package cmd

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	gitwrite "github.com/birdtable/skein/internal/adapters/git"
	"github.com/birdtable/skein/internal/app/bareclone"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/step"
	"github.com/birdtable/skein/internal/kernel/workspace"
	"github.com/birdtable/skein/internal/plan"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// flippedClone is a clone with a work tree whose core.bare a hook wrote true.
func flippedClone(t *testing.T, root, name string) string {
	t.Helper()
	clone := filepath.Join(root, name)
	gitAs(t, root, "init", "-q", "-b", "main", clone)
	gitAs(t, clone, "config", "core.bare", "true")
	return clone
}

// A round sets core.bare back to false in a fleet clone that has a work
// tree and was written bare, logs it to the ledger with its reason, leaves
// one whose config.lock another git holds (and its lock), and touches no
// clone that is not flipped. status and doctor name a flipped clone and the
// repair, and change nothing.
//
// What it costs when this fails: a flipped clone blocks every lane's push
// until a person finds it, or skein writes into a config another git holds.
func TestARoundSetsAFlippedBareCloneBackAndNamesIt(t *testing.T) {
	t.Parallel()
	w := workspace.GitWrite(gitwrite.Writer{})
	dirs := ownDirs(t)
	ctx := context.Background()
	root := isolate.TempDir(t)
	flipped, held, fine := flippedClone(t, root, "flipped"), flippedClone(t, root, "held"), filepath.Join(root, "fine")
	gitAs(t, root, "init", "-q", "-b", "main", fine)
	clones := []string{flipped, held, fine, flipped}

	if lines := bareclone.Lines(ctx, w, clones); len(lines) != 2 || !strings.Contains(lines[0], "clone "+flipped+" has core.bare=true but a work tree") || !strings.Contains(lines[0], "config core.bare false") {
		t.Errorf("the findings status and doctor print: %q", lines)
	}
	if lines := bareclone.Planned(ctx, w, clones); len(lines) != 2 || !strings.Contains(lines[0], "set core.bare back to false in "+flipped) {
		t.Errorf("the plan shows the repair first: %q", lines)
	}
	lock := filepath.Join(held, ".git", "config.lock")
	if err := os.WriteFile(lock, []byte("another git's"), 0o600); err != nil {
		t.Fatal(err)
	}
	repaired, left := bareclone.Repair(ctx, w, dirs, "tidy", plan.BySkein, clones)
	if len(repaired) != 1 || !strings.Contains(repaired[0], "set core.bare back to false in "+flipped) {
		t.Errorf("repaired: %q", repaired)
	}
	if len(left) != 1 || !strings.Contains(left[0], held) || !strings.Contains(left[0], "another git holds") || !strings.Contains(left[0], "later round") {
		t.Errorf("left: %q", left)
	}
	if got := gitAs(t, flipped, "config", "--local", "core.bare"); got != "false" {
		t.Errorf("the flipped clone: core.bare %s", got)
	}
	if got := gitAs(t, held, "config", "--local", "core.bare"); got != "true" {
		t.Errorf("the clone under a held lock: core.bare %s", got)
	}
	if b, err := os.ReadFile(lock); err != nil || string(b) != "another git's" {
		t.Errorf("the lock was touched: %q %v", b, err)
	}
	lines, _, err := ledger.Read(dirs, "tidy")
	if err != nil || len(lines) != 1 || lines[0].Action != ledger.BareRepaired || lines[0].Reason != repaired[0] {
		t.Errorf("the ledger: %v %+v", err, lines)
	}
	if again, _ := bareclone.Repair(ctx, w, dirs, "tidy", plan.BySkein, []string{flipped}); len(again) != 0 {
		t.Errorf("a repaired clone is repaired again: %q", again)
	}
}

// leftMidway is git whose repair is made, its round given up on then, and
// which returns once the round was left.
type leftMidway struct {
	workspace.GitWrite
	giveUp func()
	left   chan struct{}
}

func (g leftMidway) UnflipBare(ctx context.Context, clone, lock string) error {
	err := g.GitWrite.UnflipBare(ctx, clone, lock)
	g.giveUp()
	<-g.left
	return err
}

// A repair let in before its round was given up on is told in the ledger,
// though the round was left between the two, and one after it is not made.
//
// What it costs when this fails: skein changed a clone's config and no line
// says so, or a round given up on writes into a clone beside the next.
func TestARepairAndItsLineAreOneActOfARound(t *testing.T) {
	t.Parallel()
	dirs, root := ownDirs(t), isolate.TempDir(t)
	first, second := flippedClone(t, root, "first"), flippedClone(t, root, "second")
	ctx, giveUp := context.WithCancel(t.Context())
	w := leftMidway{GitWrite: gitwrite.Writer{}, giveUp: giveUp, left: make(chan struct{})}
	err := step.Run(ctx, step.Limits{Late: func(int) { close(w.left) }}, func(ctx context.Context) error {
		ctx = context.WithoutCancel(ctx) // git's own calls go on: what stops the second is the step
		bareclone.Repair(ctx, w, dirs, "tidy", plan.BySkein, []string{first, second})
		return nil
	})
	if !errors.Is(err, step.ErrLeft) {
		t.Fatalf("the round: %v, want it left", err)
	}
	lines, _, err := ledger.Read(dirs, "tidy")
	if err != nil || len(lines) != 1 || !strings.Contains(lines[0].Reason, first) {
		t.Errorf("the ledger: %v %+v, want the one repair of %s", err, lines, first)
	}
	if got := gitAs(t, second, "config", "--local", "core.bare"); got != "true" {
		t.Errorf("the clone after it: core.bare %s, want it left for the next round", got)
	}
}
