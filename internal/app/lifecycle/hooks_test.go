package lifecycle

import (
	"context"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
)

type foundHooks []spec.HookFinding

func (f foundHooks) HookFindings(context.Context, string, string) ([]spec.HookFinding, error) {
	return f, nil
}

// Each kind of hook finding is said in its own words, with the fix its cause
// asks for, and a build that wired no hook reader reads none.
//
// What it costs when this fails: doctor says an orphan shim as a missing
// program and sends a person to install what nothing runs, or says nothing
// of a hook it could not read.
func TestEachHookFindingIsSaidWithItsFix(t *testing.T) {
	var none HookSet
	if u := none.Add(context.Background(), "builder", "/box/acme", ""); u != nil || none.Lines() != nil {
		t.Errorf("no reader wired: %q, %q", u, none.Lines())
	}
	defer spec.RegisterHooks(foundHooks{
		{Hook: "pre-commit", Path: "/r/pre-commit", Kind: spec.HookNeedsProgram, Need: "lefthook"},
		{Hook: "pre-push", Path: "/r/pre-push", Kind: spec.HookOrphanShim, Need: "husky", ExitsWithout: true},
		{Hook: "commit-msg", Path: "/r/commit-msg", Kind: spec.HookInterpreter, Need: "node"},
		{Hook: "post-merge", Path: "/r/post-merge", Kind: spec.HookNoOp},
		{Hook: "update", Path: "/r/update", Kind: spec.HookUnreadable, Detail: "permission denied"},
	})()
	var s HookSet
	s.Add(context.Background(), "builder", "/box/acme", "/box/bin")
	got := strings.Join(s.Lines(), "\n")
	for _, want := range []string{
		"builder: this repo's pre-commit hook needs lefthook, which is not on their PATH, so the hook fails for want of it and not for the code: install it",
		"builder: this repo's pre-push hook is a husky shim and the repo tracks no husky config, so it runs nothing. It exits 0 when husky is missing, so it guards nothing. Remove the shim (/r/pre-push); skein never removes a hook",
		"builder: this repo's commit-msg hook names node, which is not on their PATH",
		"builder: this repo's post-merge hook does nothing but exit 0, so it guards nothing (/r/post-merge)",
		"builder: this repo's update hook could not be read (permission denied), and is not assumed fine",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("lines lack %q:\n%s", want, got)
		}
	}
}
