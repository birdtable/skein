package gitread

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/go-proc/proc"
	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/tooling/isolate"
)

// hookRepo is a git repository in a temp folder, with a first commit so it
// can have worktrees.
func hookRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	gitIn(t, dir, "init", "-q", "-b", "main")
	gitIn(t, dir, "config", "user.email", "t@example.com")
	gitIn(t, dir, "config", "user.name", "t")
	write(t, filepath.Join(dir, "README.md"), "hi\n", 0o644)
	gitIn(t, dir, "add", "README.md")
	gitIn(t, dir, "commit", "-q", "-m", "first")
	return dir
}

func write(t *testing.T, path, body string, mode os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), mode); err != nil {
		t.Fatal(err)
	}
}

// pathWith is a PATH of one folder that holds the named programs.
func pathWith(t *testing.T, names ...string) string {
	t.Helper()
	d := t.TempDir()
	for _, n := range names {
		write(t, filepath.Join(d, n), "#!/bin/sh\nexit 0\n", 0o755)
	}
	return d
}

// lefthookShim is the hook lefthook installs, as it writes it: it exits 0
// when lefthook is not on the PATH, and runs it when it is.
func lefthookShim(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "hooks", "lefthook-shim"))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func kinds(fs []HookFinding) string {
	var out []string
	for _, f := range fs {
		out = append(out, f.Hook+":"+f.Kind+":"+f.Need)
	}
	return strings.Join(out, ",")
}

// A repo that tracks a hook manager's config and whose hook execs a program
// that is not on the agent's PATH is the first case: the hook fails for want
// of a binary and not for the code, and an agent reaches for --no-verify. With
// the program on the PATH there is nothing to say. The port reads a PATH
// that is "" as skein's own, which a session whose roster sets none
// inherits.
//
// What it costs when this fails: package-engineer commits with --no-verify
// three times and nothing told it or its lead why.
func TestADeclaredManagerWhoseProgramIsNotOnThePathIsFound(t *testing.T) {
	dir := hookRepo(t)
	write(t, filepath.Join(dir, "lefthook.yml"), "pre-commit:\n  commands: {}\n", 0o644)
	gitIn(t, dir, "add", "lefthook.yml")
	write(t, filepath.Join(dir, ".git", "hooks", "pre-commit"), lefthookShim(t), 0o755)
	h, err := ReadHooks(context.Background(), "", dir)
	if err != nil {
		t.Fatal(err)
	}
	if !h.Declared["lefthook"] || len(h.Hooks) != 1 || h.Hooks[0].Manager != "lefthook" {
		t.Fatalf("hooks %+v", h)
	}
	if got := kinds(h.Findings(pathWith(t, "sh"))); got != "pre-commit:needs-program:lefthook" {
		t.Errorf("without the program: %s", got)
	}
	if got := kinds(h.Findings(pathWith(t, "lefthook"))); got != "" {
		t.Errorf("with it: %s", got)
	}
	port := HookPort{Path: pathWith(t, "lefthook")}
	if fs, err := port.HookFindings(context.Background(), dir, ""); err != nil || len(fs) != 0 {
		t.Errorf("no PATH given, skein's own has it: %s, %v", kinds(fs), err)
	}
	if fs, _ := port.HookFindings(context.Background(), dir, pathWith(t, "sh")); kinds(fs) != "pre-commit:needs-program:lefthook" {
		t.Errorf("the session's own PATH, without it: %s", kinds(fs))
	}
}

// A shim of a manager whose config the repo does not track runs nothing, so
// installing the program fixes nothing: the finding says to remove the shim,
// and that it exits 0 without the program. It is found whether or not the
// program is on the PATH.
//
// What it costs when this fails: skein tells an agent to install a program
// that would not change what the hook does.
func TestAnOrphanShimIsFoundWhetherOrNotTheProgramIsThere(t *testing.T) {
	dir := hookRepo(t)
	write(t, filepath.Join(dir, ".git", "hooks", "prepare-commit-msg"), lefthookShim(t), 0o755)
	h, err := ReadHooks(context.Background(), "", dir)
	if err != nil {
		t.Fatal(err)
	}
	if h.Declared["lefthook"] {
		t.Error("a config that is not there was read as tracked")
	}
	for _, path := range []string{pathWith(t, "sh"), pathWith(t, "sh", "lefthook")} {
		fs := h.Findings(path)
		if len(fs) != 1 || fs[0].Kind != HookOrphanShim || fs[0].Need != "lefthook" || !fs[0].ExitsWithout || !strings.HasSuffix(fs[0].Path, filepath.Join("hooks", "prepare-commit-msg")) {
			t.Errorf("path %s: %+v", path, fs)
		}
	}
	// a config that exists but is not tracked is not tracked
	write(t, filepath.Join(dir, "lefthook.yml"), "x: 1\n", 0o644)
	h, _ = ReadHooks(context.Background(), "", dir)
	if h.Declared["lefthook"] {
		t.Error("an untracked config was read as tracked")
	}
}

// The interpreter a hook names is resolved too, directly or through env, and a
// hook that does nothing but succeed is said to guard nothing; a real one is
// not.
func TestAnInterpreterThatIsNotThereAndAHookThatDoesNothingAreFound(t *testing.T) {
	dir := hookRepo(t)
	hooks := filepath.Join(dir, ".git", "hooks")
	write(t, filepath.Join(hooks, "pre-push"), "#!/usr/bin/env node\nconsole.log(1)\n", 0o755)
	write(t, filepath.Join(hooks, "commit-msg"), "#!/bin/sh\n# nothing\nexit 0\n", 0o755)
	write(t, filepath.Join(hooks, "pre-commit"), "#!/bin/sh\nmake check\n", 0o755)
	write(t, filepath.Join(hooks, "pre-commit.sample"), "#!/bin/sh\nexit 0\n", 0o755)
	write(t, filepath.Join(hooks, "helper.sh"), "#!/bin/sh\nexit 0\n", 0o755)
	h, err := ReadHooks(context.Background(), "", dir)
	if err != nil {
		t.Fatal(err)
	}
	got := kinds(h.Findings(pathWith(t, "sh")))
	if !strings.Contains(got, "pre-push:interpreter:node") || !strings.Contains(got, "commit-msg:no-op:") || strings.Contains(got, "pre-commit:") || strings.Contains(got, "helper") {
		t.Errorf("findings %s", got)
	}
	if got := kinds(h.Findings(pathWith(t, "sh", "node"))); strings.Contains(got, "interpreter") {
		t.Errorf("with node on the PATH: %s", got)
	}
	if !OnPath(filepath.ToSlash(filepath.Join(pathWith(t, "sh"), "sh")), "") || OnPath("/no/such/program", "") {
		t.Error("an absolute interpreter is not resolved as it is")
	}
}

// On Windows git runs a hook by the last part of its first line's path, with
// the sh Git for Windows ships, and finds a program and a script a package
// manager put on the PATH. A .cmd alone is not found: that sh does not run it
// by the bare name.
//
// What it costs when this fails: every seat on Windows is told its hooks
// can't run for want of /bin/sh while git runs them.
func TestOnWindowsAHookRunsByItsInterpretersName(t *testing.T) {
	t.Parallel()
	dir := hookRepo(t)
	hooks := filepath.Join(dir, ".git", "hooks")
	write(t, filepath.Join(dir, "lefthook.yml"), "pre-commit:\n  commands: {}\n", 0o644)
	gitIn(t, dir, "add", "lefthook.yml")
	write(t, filepath.Join(hooks, "commit-msg"), "#!/nowhere/nosuchsh\nmake check\n", 0o755)
	write(t, filepath.Join(hooks, "post-commit"), "#!/usr/local/bin/node\nconsole.log(1)\n", 0o755)
	write(t, filepath.Join(hooks, "pre-commit"), lefthookShim(t), 0o755)
	write(t, filepath.Join(hooks, "pre-push"), "#!/usr/bin/env bash\nmake check\n", 0o755)
	h, err := ReadHooks(context.Background(), "", dir)
	if err != nil {
		t.Fatal(err)
	}
	bare := isolate.TempDir(t)
	want := "commit-msg:interpreter:/nowhere/nosuchsh,post-commit:interpreter:/usr/local/bin/node,pre-commit:needs-program:lefthook"
	if got := kinds(h.findings(bare, '\\')); got != want {
		t.Errorf("nothing on the PATH: %s, want %s", got, want)
	}
	// Elsewhere the same interpreter is looked for by the path its line names.
	if got := kinds(h.findings(bare, '/')); !strings.Contains(got, "commit-msg:interpreter:/nowhere/nosuchsh") {
		t.Errorf("with another separator: %s, want the absent interpreter found", got)
	}
	cmd := pathWith(t, "lefthook.cmd")
	if got := kinds(h.findings(cmd, '\\')); !strings.Contains(got, "pre-commit:needs-program:lefthook") {
		t.Errorf("with lefthook.cmd alone: %s, want lefthook still needed", got)
	}
	full := pathWith(t, proc.LocalFileName("node"), "lefthook")
	want = "commit-msg:interpreter:/nowhere/nosuchsh"
	if got := kinds(h.findings(full, '\\')); got != want {
		t.Errorf("with node and a script lefthook: %s, want %s", got, want)
	}
}

// The folder is git's own answer: core.hooksPath where set, and a worktree
// shares the repo's hooks, so an agent in a worktree meets the same hooks.
// A hook is read and never run.
//
// What it costs when this fails: the check reads .git/hooks while git runs
// .githooks, or a read of a hook runs it, outside the agent's guards.
func TestTheHooksFolderIsGitsOwnAndAHookIsNeverRun(t *testing.T) {
	dir := hookRepo(t)
	marker := filepath.Join(t.TempDir(), "ran")
	write(t, filepath.Join(dir, ".git", "hooks", "pre-commit"), "#!/bin/sh\ntouch "+marker+"\nexit 0\n", 0o755)
	wt := filepath.Join(t.TempDir(), "wt")
	gitIn(t, dir, "worktree", "add", "-q", "-b", "agent", wt)
	h, err := ReadHooks(context.Background(), "", wt)
	if err != nil {
		t.Fatal(err)
	}
	want, _ := filepath.EvalSymlinks(filepath.Join(dir, ".git", "hooks"))
	got, _ := filepath.EvalSymlinks(h.Dir)
	if got != want || len(h.Hooks) != 1 {
		t.Errorf("a worktree's hooks folder is %s, want the repo's %s (%d hooks)", got, want, len(h.Hooks))
	}
	gitIn(t, dir, "config", "core.hooksPath", ".githooks")
	write(t, filepath.Join(dir, ".githooks", "pre-push"), "#!/bin/sh\nmake check\n", 0o755)
	h, err = ReadHooks(context.Background(), "", dir)
	if err != nil || len(h.Hooks) != 1 || h.Hooks[0].Name != "pre-push" {
		t.Errorf("core.hooksPath: %+v, %v", h, err)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Error("a hook was run")
	}
	if _, err := ReadHooks(context.Background(), "", t.TempDir()); err == nil {
		t.Error("a folder that is no repository read as one")
	}
}

// A hook that cannot be read is said, not assumed fine.
func TestAHookThatCannotBeReadIsSaidAndNotAssumedFine(t *testing.T) {
	dir := hookRepo(t)
	// a link to itself: no system and no account reads it, root neither
	p := filepath.Join(dir, ".git", "hooks", "pre-commit")
	testkit.Link(t, p, p)
	h, err := ReadHooks(context.Background(), "", dir)
	if err != nil {
		t.Fatal(err)
	}
	if fs := h.Findings(pathWith(t, "sh")); len(fs) != 1 || fs[0].Kind != HookUnreadable || fs[0].Detail == "" {
		t.Errorf("findings %+v", fs)
	}
}

func TestOnPathNeedsAnExecutableFileInAFolderOfThePath(t *testing.T) {
	a, b := pathWith(t, "tool"), t.TempDir()
	write(t, filepath.Join(b, "plain"), "x", 0o644)
	if !OnPath("tool", b+string(filepath.ListSeparator)+a) || OnPath("tool", b) || OnPath("plain", b) || OnPath("tool", "") || OnPath("tool", string(filepath.ListSeparator)) {
		t.Error("PATH lookup")
	}
}
