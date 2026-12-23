package git

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/adapters/gitread"
	"github.com/birdtable/skein/internal/kernel/workspace"
)

// A-02: a worktree add checks files out of the main clone, whose
// .git/config every agent with a worktree of it can write. With the check
// the binary wires (gitread.RefuseCheckoutConfig over gitrun.Programs), a
// filter.x.smudge set in the clone's own config, in its config.worktree or
// behind its include.path, and a hook of git's config, refuse the add,
// naming the key: no folder, and the planted program never runs. Without
// the check, gitrun's own refusal still runs nothing. The controls
// are the same add by plain git, which runs the program.
//
// What it costs when this fails: an agent that writes a filter or a config
// hook into the main clone has the next agent's start run its program as the
// operator, around every guard skein puts on an agent.
func TestAWorktreeAddRefusesAProgramTheMainClonesConfigNames(t *testing.T) {
	t.Parallel()
	plant := map[string]struct {
		key string
		set func(t *testing.T, clone, program string)
	}{
		"local": {"filter.x.smudge", func(t *testing.T, clone, program string) {
			t.Helper()
			gitIn(t, clone, "config", "filter.x.smudge", program)
		}},
		"worktree": {"filter.x.smudge", func(t *testing.T, clone, program string) {
			t.Helper()
			gitIn(t, clone, "config", "extensions.worktreeConfig", "true")
			gitIn(t, clone, "config", "--worktree", "filter.x.smudge", program)
		}},
		"include": {"filter.x.smudge", func(t *testing.T, clone, program string) {
			t.Helper()
			inc := filepath.Join(filepath.Dir(clone), "included")
			if err := os.WriteFile(inc, []byte("[filter \"x\"]\n\tsmudge = "+program+"\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			gitIn(t, clone, "config", "include.path", inc)
		}},
		"hook": {"hook.x.command", func(t *testing.T, clone, program string) {
			t.Helper()
			gitIn(t, clone, "config", "hook.x.command", program)
			gitIn(t, clone, "config", "hook.x.event", "post-checkout")
		}},
	}
	for name, p := range plant {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			refusedAdd(t, name == "local" || name == "hook", p.key, p.set)
		})
	}
}

// refusedAdd plants a program with set in a clone, and holds the wired add
// to a refusal naming key, with no folder and no mark, and the add without
// the check to running nothing; control adds once by plain git first, which
// must run it.
func refusedAdd(t *testing.T, control bool, key string, set func(t *testing.T, clone, program string)) {
	t.Helper()
	clone, at := cloned(t)
	root := t.TempDir()
	// spelled with slashes: git's config and sh both read a backslash as an
	// escape
	mark, program := filepath.ToSlash(filepath.Join(root, "mark")), filepath.ToSlash(filepath.Join(root, "prog.sh"))
	if err := os.WriteFile(program, []byte("#!/bin/sh\necho ran >>"+mark+"\ncat\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(clone, ".git", "info", "attributes"), []byte("*.txt filter=x\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	set(t, clone, program)
	base := workspace.Ref{Name: "origin/main", Commit: at}
	noHook := false
	if control {
		gitIn(t, clone, "worktree", "add", "--no-track", "-b", "skein/control", filepath.Join(root, "control"), base.Name)
		switch _, err := os.Stat(mark); {
		case err == nil:
			_ = os.Remove(mark)
		case strings.HasPrefix(key, "hook."):
			// a git older than config hooks (2.47.3) runs no
			// hook.<name>.command, so the control proves nothing there;
			// the wired refusal below is held all the same, and the bare
			// add, which such a git has nothing to refuse in, is not
			noHook = true
			t.Logf("control: %s ran no hook a config names", gitIn(t, clone, "version"))
		default:
			t.Fatal("control: plain git ran no planted program, so the test proves nothing")
		}
	}
	// the control ran PATH's git; the add below runs the git gitrun.Find finds,
	// which on a Mac runner is Apple's, older than config hooks, and refuses
	// nothing of a hook
	if strings.HasPrefix(key, "hook.") && !configHooks(t) {
		noHook = true
	}
	dir := filepath.Join(root, "agent")
	err := (Writer{Refuse: gitread.RefuseCheckoutConfig}).WorktreeAdd(context.Background(), clone, dir, "skein/agent", base, true)
	if err == nil || !strings.Contains(err.Error(), key) || !strings.Contains(err.Error(), "git worktree add not run") {
		t.Errorf("a planted %s: %v", key, err)
	}
	if exists(dir) {
		t.Error("the refused add made its folder")
	}
	bare := filepath.Join(root, "bare")
	if err := (Writer{}).WorktreeAdd(context.Background(), clone, bare, "skein/bare", base, true); err == nil && !noHook {
		t.Error("the add without the check was not refused")
	}
	if b, err := os.ReadFile(mark); err == nil {
		t.Errorf("the add ran the planted program:\n%s", b)
	}
}

// A clean clone, with the keys hatch's arm and a person's fsmonitor set, is
// added as before with the check wired: every git of skein's pins both off.
//
// What it costs when this fails: every clone hatch armed refuses its
// agents' worktrees.
func TestAWorktreeAddWithTheCheckAddsACleanClone(t *testing.T) {
	t.Parallel()
	wired := Writer{Refuse: gitread.RefuseCheckoutConfig}
	clone, at := cloned(t)
	gitIn(t, clone, "config", "core.hooksPath", ".githooks") // hatch's arm sets it, and every git skein runs pins it
	gitIn(t, clone, "config", "core.fsmonitor", "true")
	dir := filepath.Join(t.TempDir(), "agent")
	if err := wired.WorktreeAdd(context.Background(), clone, dir, "skein/agent", workspace.Ref{Name: "origin/main", Commit: at}, true); err != nil {
		t.Fatalf("a clean clone: %v", err)
	}
	if got := gitIn(t, dir, "rev-parse", "HEAD"); got != at {
		t.Errorf("the worktree is at %s, want %s", got, at)
	}
}

// A clone's own config that names where a fetch goes or as
// whom, and no program (credential.useHttpPath, url.<base>.insteadOf), is
// added as before with the check wired, as main's check added it; a
// credential helper beside them is still refused.
//
// What it costs when this fails: every agent start of a clone that sets
// either key fails its worktree add, saying it names a program.
func TestAWorktreeAddTakesACloneWhoseConfigNamesNoProgram(t *testing.T) {
	t.Parallel()
	wired := Writer{Refuse: gitread.RefuseCheckoutConfig}
	clone, at := cloned(t)
	gitIn(t, clone, "config", "credential.useHttpPath", "true")
	gitIn(t, clone, "config", "url.https://box.example.com/.insteadOf", "https://example.com/")
	base := workspace.Ref{Name: "origin/main", Commit: at}
	if err := wired.WorktreeAdd(context.Background(), clone, filepath.Join(t.TempDir(), "agent"), "skein/agent", base, true); err != nil {
		t.Fatalf("a clone that names no program: %v", err)
	}
	gitIn(t, clone, "config", "credential.helper", "store")
	err := wired.WorktreeAdd(context.Background(), clone, filepath.Join(t.TempDir(), "other"), "skein/other", base, true)
	if err == nil || !strings.Contains(err.Error(), "credential.helper") {
		t.Errorf("a credential helper in the clone's own config: %v", err)
	}
}
