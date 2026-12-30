package lifecycle

import (
	"context"
	"errors"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// clonesRead is spec.HookReads over a made-up machine: the clones there, the
// folders origin's default branch holds, the managers' shims and where
// git runs hooks from.
type clonesRead struct {
	there    map[string]bool
	onRef    []string
	managers []string
	armedAt  map[string]bool
	at       string // the commit origin's default branch is at
}

func (c clonesRead) Cloned(main string) bool { return c.there[main] }
func (c clonesRead) Default(context.Context, string) (string, string, error) {
	return "origin/main", c.at, nil
}

func (c clonesRead) HooksOnRef(_ context.Context, _, _ string, folders []string) (string, error) {
	for _, f := range folders {
		if slices.Contains(c.onRef, f) {
			return f, nil
		}
	}
	return "", nil
}

func (c clonesRead) Managers(context.Context, string) (string, []string, error) {
	return "/box/acme/.git/hooks", c.managers, nil
}

func (c clonesRead) PointsArmed(_ context.Context, dir string) (bool, string, error) {
	return c.armedAt[dir], "/box/acme/.git/hooks", nil
}

// armer is a HookArmer that records each arm and says armed for the
// clones in ok.
type armer struct {
	ok    map[string]bool
	err   error
	armed []string
}

func (a *armer) Armed(_ context.Context, dir, folder, from string) (bool, string, error) {
	return a.ok[dir], "core.hooksPath is not " + folder + " from " + from, a.err
}

func (a *armer) Arm(_ context.Context, dir, folder, from string) error {
	a.armed = append(a.armed, dir+" "+folder+" "+from)
	return a.err
}

func clones(rows ...[4]string) func(func(agent, repo, main, hooks string) bool) {
	return func(yield func(agent, repo, main, hooks string) bool) {
		for _, r := range rows {
			if !yield(r[0], r[1], r[2], r[3]) {
				return
			}
		}
	}
}

// A start in a repo whose clone is not armed is preceded by an arm
// from origin's default branch, the roster's folder or the first of hooks/
// and .githooks/ the branch holds; a clone not there yet is armed once it
// is, its folder read then; a tool or none arms nothing; a missing hatch is
// a warning and the start goes ahead (R9).
//
// What it costs when this fails: a fresh clone pushes past the repo's own
// gate, or a machine without hatch refuses every start.
func TestAStartArmsItsClonesHooksFromTheDefaultBranch(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	r := clonesRead{there: map[string]bool{"/box/acme": true}, onRef: []string{".githooks"}}
	a := &armer{ok: map[string]bool{}}

	step, warn := ArmStep(ctx, r, a, "acme/shop", "/box/acme", "")
	if warn != "" || step == nil || step.Folder != ".githooks" || step.From != "refs/remotes/origin/main" {
		t.Fatalf("detected: %+v %q", step, warn)
	}
	if line := filepath.ToSlash(ArmLine(*step)); !strings.Contains(line, ".githooks on refs/remotes/origin/main into /box/acme/.git/hatch-hooks") {
		t.Errorf("line: %s", line)
	}
	if step, _ = ArmStep(ctx, r, a, "acme/shop", "/box/acme", "ci/hooks"); step == nil || step.Folder != path.Join("ci", "hooks") {
		t.Errorf("the roster's folder: %+v", step)
	}
	for _, setting := range []string{"none", "lefthook", "husky"} {
		if step, warn := ArmStep(ctx, r, a, "acme/shop", "/box/acme", setting); step != nil || warn != "" {
			t.Errorf("%s arms: %+v %q", setting, step, warn)
		}
	}
	if step, _ := ArmStep(ctx, clonesRead{there: map[string]bool{"/box/acme": true}}, a, "acme/shop", "/box/acme", ""); step != nil {
		t.Errorf("a branch with no hooks folder arms: %+v", step)
	}
	a.ok["/box/acme"] = true
	r.armedAt = map[string]bool{"/box/acme": true}
	if step, warn := ArmStep(ctx, r, a, "acme/shop", "/box/acme", ""); step != nil || warn != "" {
		t.Errorf("armed already: %+v %q", step, warn)
	}

	later, _ := ArmStep(ctx, r, a, "acme/shop", "/box/new", "")
	if later == nil || later.Folder != "" {
		t.Fatalf("not cloned yet: %+v", later)
	}
	if err := ArmNow(ctx, r, a, *later); err != nil || len(a.armed) != 1 || a.armed[0] != "/box/new .githooks refs/remotes/origin/main" {
		t.Errorf("arm once cloned: %v %q", err, a.armed)
	}

	a.ok, a.err = map[string]bool{}, spec.ErrNoArmer
	step, warn = ArmStep(ctx, r, a, "acme/shop", "/box/acme", "")
	if step != nil || !strings.Contains(warn, "hatch, which arms a clone's hooks, is not on PATH") || !strings.Contains(warn, "the start goes ahead") {
		t.Errorf("no hatch: %+v %q", step, warn)
	}
}

// Doctor and check read each clone through hatch hook armed and name
// its agents when its pushes run none of its repo's hooks; a tool's setting
// is said when none of its hooks is where git runs them; status reads only
// git's config. A missing hatch is one line, not one per repo.
//
// What it costs when this fails: an unarmed clone reads green, or the red
// line names no agent to fix.
func TestAnUnarmedCloneIsRedNamingItsAgents(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	r := clonesRead{there: map[string]bool{"/box/acme": true, "/box/tools": true}, onRef: []string{"hooks"}}
	a := &armer{ok: map[string]bool{"/box/tools": true}}
	cs := clones(
		[4]string{"builder-1", "acme/shop", "/box/acme", ""},
		[4]string{"builder-2", "acme/shop", "/box/acme", ""},
		[4]string{"hub", "acme/tools", "/box/tools", ""},
		[4]string{"later", "acme/new", "/box/new", ""},
	)
	red := Unarmed(ctx, r, a, cs)
	if len(red) != 1 || !strings.HasPrefix(red[0], "builder-1, builder-2: acme/shop's pushes do not run hooks from refs/remotes/origin/main: core.hooksPath") {
		t.Errorf("unarmed: %q", red)
	}
	if off := PointsOff(ctx, r, cs); len(off) != 2 || !strings.HasPrefix(off[0], "builder-1, builder-2: acme/shop's pushes run hooks from /box/acme/.git/hooks") {
		t.Errorf("status: %q", off)
	}

	tool := clones([4]string{"builder-1", "acme/shop", "/box/acme", "lefthook"})
	if red := Unarmed(ctx, r, a, tool); len(red) != 1 || !strings.Contains(red[0], "names lefthook for its hooks, and no lefthook hook is in /box/acme/.git/hooks") {
		t.Errorf("a tool with no hooks: %q", red)
	}
	r.managers = []string{"lefthook"}
	if red := Unarmed(ctx, r, a, tool); len(red) != 0 {
		t.Errorf("a tool with its hooks: %q", red)
	}

	a.err = spec.ErrNoArmer
	if red := Unarmed(ctx, r, a, cs); len(red) != 1 || !strings.Contains(red[0], "install hatch") {
		t.Errorf("no hatch: %q", red)
	}
	a.err = errors.New("exit 2")
	if red := Unarmed(ctx, r, a, cs); len(red) != 2 || !strings.Contains(red[0], "hooks not read: exit 2") {
		t.Errorf("unread: %q", red)
	}
}

// A clone armed from an older pin of hatch reads not armed to hatch
// hook armed, which compares the clone's hatch.pin with tools/hatch.mod on
// origin's default branch, so the start arms it again; a clone whose pin
// matches reads armed, and nothing runs.
//
// What it costs when this fails: after a bump of the pinned hatch every
// push from the repo's worktrees reads red on armed until a person arms
// the clone by hand.
func TestAPinChangeOnTheDefaultBranchArmsTheCloneAgain(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	r := clonesRead{there: map[string]bool{"/box/acme": true}, onRef: []string{"hooks"}, armedAt: map[string]bool{"/box/acme": true}}

	stale := &pinArmer{pin: "mod 1111 2222 v0.15.1", from: map[string]string{"/box/acme": "mod 3333 4444 v0.16.0"}}
	step, warn := ArmStep(ctx, r, stale, "acme/shop", "/box/acme", "")
	if warn != "" || step == nil || step.Folder != "hooks" {
		t.Fatalf("a stale pin: %+v %q", step, warn)
	}
	if err := ArmNow(ctx, r, stale, *step); err != nil || len(stale.armed) != 1 || stale.armed[0] != "/box/acme hooks refs/remotes/origin/main" {
		t.Fatalf("armed again: %v %q", err, stale.armed)
	}
	if step, warn := ArmStep(ctx, r, stale, "acme/shop", "/box/acme", ""); step != nil || warn != "" {
		t.Errorf("armed once is armed: %+v %q", step, warn)
	}

	same := &pinArmer{pin: "mod 3333 4444 v0.16.0", from: map[string]string{"/box/acme": "mod 3333 4444 v0.16.0"}}
	if step, warn := ArmStep(ctx, r, same, "acme/shop", "/box/acme", ""); step != nil || warn != "" || len(same.armed) != 0 || same.reads != 1 {
		t.Errorf("a matching pin: %+v %q armed %q reads %d", step, warn, same.armed, same.reads)
	}
}

// pinArmer is a HookArmer that reads armed as hatch does: the pin the clone
// was armed with against the one origin's default branch holds, by clone.
type pinArmer struct {
	pin   string
	from  map[string]string
	armed []string
	reads int
}

func (a *pinArmer) Armed(_ context.Context, dir, _, from string) (bool, string, error) {
	a.reads++
	if a.pin != a.from[dir] {
		return false, "hatch.pin records " + a.pin + ", and tools/hatch.mod of " + from + " pins " + a.from[dir] + ": run hatch hook arm", nil
	}
	return true, "", nil
}

func (a *pinArmer) Arm(_ context.Context, dir, folder, from string) error {
	a.armed = append(a.armed, dir+" "+folder+" "+from)
	a.pin = a.from[dir]
	return nil
}

// A clone hatch reads as armed, whose core.hooksPath a repo's own install
// moved to another folder, is armed again: the step is in the plan, which
// a real run applies, and arming points git back. A clone git already
// points at the armed folder is left alone. A repo whose default branch holds
// no hooks folder, with no roster setting and no manager's shim, is named by
// doctor as running no pre-push; one with a manager's shim, or whose roster
// says none, is not.
//
// What it costs when this fails: a push from a repo whose install moved the
// hooks folder runs no gate, and nothing says so.
func TestAMovedHooksPathIsArmedBackAndARepoWithNoPrePushIsNamed(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	r := clonesRead{there: map[string]bool{"/box/acme": true}, onRef: []string{"hooks"}}
	a := &armer{ok: map[string]bool{"/box/acme": true}}

	step, warn := ArmStep(ctx, r, a, "acme/shop", "/box/acme", "")
	if warn != "" || step == nil || step.Folder != "hooks" {
		t.Fatalf("a moved hooksPath: %+v %q", step, warn)
	}
	if len(a.armed) != 0 {
		t.Errorf("the step only plans: %q", a.armed)
	}
	if err := ArmNow(ctx, r, a, *step); err != nil || len(a.armed) != 1 {
		t.Fatalf("armed back: %v %q", err, a.armed)
	}
	r.armedAt = map[string]bool{"/box/acme": true}
	if step, warn := ArmStep(ctx, r, a, "acme/shop", "/box/acme", ""); step != nil || warn != "" {
		t.Errorf("pointed at the armed folder: %+v %q", step, warn)
	}

	bare := clonesRead{there: map[string]bool{"/box/acme": true}}
	cs := clones([4]string{"builder-1", "acme/shop", "/box/acme", ""})
	if red := Unarmed(ctx, bare, a, cs); len(red) != 0 {
		t.Errorf("no pre-push is said, never red: %q", red)
	}
	if said := NoPrePush(ctx, bare, cs); len(said) != 1 || !strings.Contains(said[0], "builder-1: acme/shop's default branch holds none of hooks, .githooks") || !strings.HasSuffix(said[0], "its pushes run no pre-push") {
		t.Errorf("no pre-push: %q", said)
	}
	if said := NoPrePush(ctx, bare, clones([4]string{"builder-1", "acme/shop", "/box/acme", "none"})); len(said) != 0 {
		t.Errorf("the roster says none: %q", said)
	}
	if said := NoPrePush(ctx, r, cs); len(said) != 0 {
		t.Errorf("a branch with hooks: %q", said)
	}
	bare.managers = []string{"lefthook"}
	if said := NoPrePush(ctx, bare, cs); len(said) != 0 {
		t.Errorf("a manager's shim: %q", said)
	}
}
