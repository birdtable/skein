package lifecycle

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// branch is clonesRead whose default branch moves: at is its commit.
type branch struct {
	clonesRead
	at string
}

func (b *branch) Default(context.Context, string) (string, string, error) {
	return "origin/main", b.at, nil
}

// countArmer is a HookArmer that counts each run of hatch, says armed for
// the clones in ok, and fails as err and armErr say.
type countArmer struct {
	ok          map[string]bool
	err, armErr error
	reads, arms int
}

func (a *countArmer) Armed(_ context.Context, dir, _, _ string) (bool, string, error) {
	a.reads++
	return a.ok[dir], "not armed", a.err
}

func (a *countArmer) Arm(_ context.Context, dir, _, _ string) error {
	a.arms++
	if a.armErr == nil {
		a.ok[dir] = true
	}
	return a.armErr
}

// The Engine's worker asks whether each clone is armed every round,
// and each ask ran hatch, through go tool where the clone pins it: a link
// a round, for a fact that changes only when origin's default branch moves.
// Kept, hatch runs once per clone, folder and commit of the branch; a
// failing read is kept too, and an arm that fails is not tried again each
// round. A missing hatch and a read the round gave up on are asked again.
//
// What it costs when this fails: every worker runs hatch on every round,
// a fleet with nothing running costs a fifth of a core, and a hatch that
// refuses is asked again forever.
func TestHatchRunsOncePerCommitOfTheDefaultBranch(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	r := &branch{clonesRead{there: map[string]bool{"/box/acme": true}, onRef: []string{"hooks"}, armedAt: map[string]bool{"/box/acme": true}}, "1111"}
	hatch := &countArmer{ok: map[string]bool{"/box/acme": true}}
	kept := KeepArmed(hatch, r)

	for range 5 {
		if step, warn := ArmStep(ctx, r, kept, "acme/shop", "/box/acme", ""); step != nil || warn != "" {
			t.Fatalf("armed: %+v %q", step, warn)
		}
	}
	if hatch.reads != 1 {
		t.Errorf("five rounds on one commit ran hatch %d times, want 1", hatch.reads)
	}

	r.at = "2222"
	hatch.ok["/box/acme"] = false
	step, _ := ArmStep(ctx, r, kept, "acme/shop", "/box/acme", "")
	if step == nil || hatch.reads != 2 {
		t.Fatalf("a moved branch is read again: %+v, %d runs", step, hatch.reads)
	}
	if err := ArmNow(ctx, r, kept, *step); err != nil || hatch.arms != 1 {
		t.Fatalf("arm: %v, %d arms", err, hatch.arms)
	}
	if step, warn := ArmStep(ctx, r, kept, "acme/shop", "/box/acme", ""); step != nil || warn != "" || hatch.reads != 2 {
		t.Errorf("armed by skein is armed, hatch not asked: %+v %q, %d runs", step, warn, hatch.reads)
	}
}

// A refusal is kept until the branch moves, and so is an arm that failed:
// the next round warns and plans no arm. A missing hatch and a cancelled
// read are not kept.
func TestAFailingHatchIsKeptUntilTheBranchMoves(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	r := &branch{clonesRead{there: map[string]bool{"/box/acme": true}, onRef: []string{"hooks"}}, "1111"}
	hatch := &countArmer{ok: map[string]bool{}, err: errors.New("hatch hook armed refused: GIT_CONFIG_NOSYSTEM is set")}
	kept := KeepArmed(hatch, r)
	for range 3 {
		if step, warn := ArmStep(ctx, r, kept, "acme/shop", "/box/acme", ""); step != nil || !strings.Contains(warn, "GIT_CONFIG_NOSYSTEM") {
			t.Fatalf("refused: %+v %q", step, warn)
		}
	}
	if hatch.reads != 1 {
		t.Errorf("a refusal ran hatch %d times in three rounds, want 1", hatch.reads)
	}

	hatch.err = spec.ErrNoArmer
	r.at = "3333"
	missing := KeepArmed(hatch, r)
	for range 2 {
		ArmStep(ctx, r, missing, "acme/shop", "/box/acme", "")
	}
	if hatch.reads != 3 {
		t.Errorf("a missing hatch is asked each time: %d runs, want 3", hatch.reads)
	}

	hatch.err = nil
	gone, cancel := context.WithCancel(ctx)
	cancel()
	fresh := &countArmer{ok: map[string]bool{}, err: context.Canceled}
	k := KeepArmed(fresh, r)
	k.Armed(gone, "/box/acme", "hooks", "refs/remotes/origin/main")
	fresh.err = nil
	k.Armed(ctx, "/box/acme", "hooks", "refs/remotes/origin/main")
	if fresh.reads != 2 {
		t.Errorf("a cancelled read is asked again: %d runs, want 2", fresh.reads)
	}

	stuck := &countArmer{ok: map[string]bool{}, armErr: errors.New("hatch hook arm refused: a dirty hooks folder")}
	k = KeepArmed(stuck, r)
	step, _ := ArmStep(ctx, r, k, "acme/shop", "/box/acme", "")
	if step == nil {
		t.Fatal("not armed plans an arm")
	}
	if err := ArmNow(ctx, r, k, *step); err == nil {
		t.Fatal("the arm's refusal is the apply's error")
	}
	step, warn := ArmStep(ctx, r, k, "acme/shop", "/box/acme", "")
	if step != nil || !strings.Contains(warn, "a dirty hooks folder") || !strings.Contains(warn, "refs/remotes/origin/main moves") || stuck.reads != 1 || stuck.arms != 1 {
		t.Errorf("a failed arm is not planned again: %+v %q, %d reads %d arms", step, warn, stuck.reads, stuck.arms)
	}
}

// A ref other than origin's default branch, or a clone whose branch could
// not be read, is never kept: hatch is asked each time, as before.
func TestARefTheKeyCannotNameIsAskedEachTime(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	hatch := &countArmer{ok: map[string]bool{"/box/acme": true}}
	k := KeepArmed(hatch, clonesRead{at: "1111"})
	for range 2 {
		k.Armed(ctx, "/box/acme", "hooks", "refs/remotes/origin/staging")
	}
	k = KeepArmed(hatch, clonesRead{})
	for range 2 {
		k.Armed(ctx, "/box/acme", "hooks", "refs/remotes/origin/main")
	}
	if hatch.reads != 4 {
		t.Errorf("unkeyed reads ran hatch %d times, want 4", hatch.reads)
	}
}
