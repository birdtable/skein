package cmd

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// armReads is a machine whose clones are there, origin's default branch
// holding .githooks, read with no git.
type armReads struct{}

func (armReads) Cloned(string) bool { return true }
func (armReads) Default(context.Context, string) (string, string, error) {
	return "origin/main", "1111", nil
}
func (armReads) HooksOnRef(context.Context, string, string, []string) (string, error) {
	return ".githooks", nil
}

func (armReads) Managers(context.Context, string) (string, []string, error) {
	return "", nil, nil
}

func (armReads) PointsArmed(context.Context, string) (bool, string, error) {
	return true, "", nil
}

// hatchFake is hatch's two calls: each arm recorded, a clone armed once
// armed.
type hatchFake struct{ armed []string }

func (h *hatchFake) Armed(_ context.Context, dir, _, _ string) (bool, string, error) {
	for _, a := range h.armed {
		if strings.HasPrefix(a, dir+" ") {
			return true, "", nil
		}
	}
	return false, "core.hooksPath is not set", nil
}

func (h *hatchFake) Arm(_ context.Context, dir, folder, from string) error {
	h.armed = append(h.armed, dir+" "+folder+" "+from)
	return nil
}

// The hooks' arming, through up and check: a roster with two agents on
// one repo plans one arm of its main clone from origin's default branch,
// ahead of the first start, and the dry run arms nothing. check is red
// naming both agents while the clone is unarmed. up --apply arms it once
// and logs it, and check reads green after; a second up arms nothing (the
// control).
//
// What it costs when this fails: a fresh clone pushes past the repo's own
// pre-push gate, or check reads green over a clone that runs no hooks.
func TestUpArmsARepoOnceAndCheckIsRedUntilItIs(t *testing.T) { //nolint:paralleltest // serial: it swaps con.DryRun() and spec.Wired's arming
	p := newProject(t, strings.Replace(threeBuilders, `builder-3 = { kind = "builder", repo = "me/acme" }`+"\n", "", 1))
	o := p.mainClone(t)
	h := &hatchFake{}
	t.Cleanup(spec.Wired.SetArmer(h))
	t.Cleanup(spec.Wired.SetHookReads(armReads{}))

	out, code := capture(t, func() int { return Check(p.file) })
	if code != ending.Code(ending.Failed) || !strings.Contains(out, "builder-1, builder-2: me/acme's pushes do not run .githooks from refs/remotes/origin/main: core.hooksPath is not set") {
		t.Fatalf("check of an unarmed clone: exit %d\n%s", code, out)
	}

	dryRun(t, true)
	out, _ = capture(t, func() int { return Up(envDirs(t), PlanOptions{File: p.file}) })
	flat := strings.Join(strings.Fields(out), " ")
	want := "would arm builder-1 me/acme's hooks from .githooks on refs/remotes/origin/main into " + filepath.Join(o.main, ".git", "hatch-hooks")
	if strings.Count(flat, want) != 1 || strings.Index(flat, want) > strings.Index(flat, "would start builder-1") || len(h.armed) != 0 {
		t.Fatalf("the dry run: want %q once, ahead of the starts, arming nothing (%q)\n%s", want, h.armed, out)
	}

	con.SetDryRun(false)
	out, _ = capture(t, func() int { return Up(envDirs(t), PlanOptions{File: p.file}) })
	if len(h.armed) != 1 || h.armed[0] != o.main+" .githooks refs/remotes/origin/main" || strings.Join(p.starts(), " ") != "builder-1 builder-2" {
		t.Fatalf("apply armed %q, started %v\n%s", h.armed, p.starts(), out)
	}
	if got := strings.Join(lines(t), "\n"); !strings.Contains(got, "armed builder-1: me/acme's hooks from .githooks") {
		t.Errorf("the ledger has no line for the arm:\n%s", got)
	}
	if out, code := capture(t, func() int { return Check(p.file) }); code != 0 || strings.Contains(out, "hooks:") {
		t.Errorf("check of an armed clone: exit %d\n%s", code, out)
	}

	p.session(t, map[string]string{"builder-1": "idle", "builder-2": "idle"})
	if out, _ = capture(t, func() int { return Up(envDirs(t), PlanOptions{File: p.file}) }); strings.Contains(out, "arm ") || len(h.armed) != 1 {
		t.Errorf("a second up armed %d\n%s", len(h.armed)-1, out)
	}
}
