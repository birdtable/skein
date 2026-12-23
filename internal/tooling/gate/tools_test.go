package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/go-files/confine"

	"github.com/birdtable/skein/internal/tooling/isolate"
)

// runnable is whether this system would run the file at path.
func runnable(t *testing.T, path string) bool {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	ok, err := confine.IsRunnableFile(f)
	if err != nil {
		t.Fatal(err)
	}
	return ok
}

// The members run copies of the Go tools, not the build cache's own,
// which another checkout's build may hold open for writing. A copy is made
// in one rename, is left as it is when it holds the same bytes, and is
// replaced when the cache's differs.
//
// What it costs when this fails: a member that execs a tool while another
// checkout writes it fails "text file busy" on Linux, red for a reason that
// says nothing about the change.
func TestTheMembersRunTheirOwnCopiesOfTheGoTools(t *testing.T) {
	t.Parallel()
	cache, dir := t.TempDir(), filepath.Join(t.TempDir(), "bin")
	// .exe on every system: Windows runs a file by its extension, Unix by its bit
	src := filepath.Join(cache, "hatch.exe")
	if err := os.WriteFile(src, []byte("one"), 0o600); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	e := lines{w: &buf}
	if code := tools(dir, []string{src}, &e); code != 0 {
		t.Fatalf("tools: exit %d: %s", code, buf.String())
	}
	dst := filepath.Join(dir, "hatch.exe")
	if got := textOf(t, dst); got != "one" {
		t.Fatalf("the copy holds %q, not the cache's", got)
	}
	if !runnable(t, dst) {
		t.Fatal("the copy is not a program")
	}
	before, err := os.Stat(dst)
	if err != nil {
		t.Fatal(err)
	}
	if code := tools(dir, []string{src}, &e); code != 0 {
		t.Fatalf("tools again: exit %d", code)
	}
	if after, err := os.Stat(dst); err != nil || !os.SameFile(before, after) {
		t.Error("a copy that held the same bytes was written again")
	}
	if err := os.WriteFile(src, []byte("two"), 0o600); err != nil {
		t.Fatal(err)
	}
	if code := tools(dir, []string{src}, &e); code != 0 {
		t.Fatalf("tools after a change: exit %d", code)
	}
	if after, err := os.Stat(dst); err != nil || os.SameFile(before, after) || textOf(t, dst) != "two" {
		t.Error("a changed tool was not copied in one rename")
	}
	if left, _ := filepath.Glob(filepath.Join(dir, ".hatch.*")); len(left) != 0 {
		t.Errorf("temp files left: %v", left)
	}
	if code := tools(dir, []string{filepath.Join(cache, "missing")}, &e); code == 0 {
		t.Error("a tool that is not there was not refused")
	}
}

// Tool-mods reads each tools/<name>.mod in a module of its own, outside
// every clone, so go mod tidy -diff sees the tool alone and not skein's
// go.mod: toolmod makes that module, the modfile and its .sum beside a go.mod
// that names the tools' module, and starts again from nothing each run.
//
// What it costs when this fails: a modfile that is not tidy passes, or one
// that is, read against skein's own go.mod, is refused for a reason that is
// not the tool's.
func TestToolModReadsAModfileInAModuleOfItsOwn(t *testing.T) {
	t.Parallel()
	state, err := stateFolder() // the tests' own, under the home testkit gives them
	if err != nil {
		t.Fatal(err)
	}
	tools := isolate.TempDir(t)
	for name, body := range map[string]string{"hatch.mod": "module x\n\ntool example.com/hatch\n", "hatch.sum": "sum\n", "gta.mod": "module y\n"} {
		if err := os.WriteFile(filepath.Join(tools, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	var out, errs bytes.Buffer
	if code := toolmod(filepath.Join(tools, "hatch.mod"), &lines{w: &out}, &lines{w: &errs}); code != 0 {
		t.Fatalf("toolmod: exit %d: %s", code, errs.String())
	}
	dir := strings.TrimSpace(out.String())
	if want := filepath.Join(state, "gate", "toolmod", "hatch"); dir != want {
		t.Errorf("toolmod made %s, want %s", dir, want)
	}
	if in, err := filepath.Rel(root(t), dir); err == nil && filepath.IsLocal(in) {
		t.Errorf("toolmod made %s, inside the clone", dir)
	}
	for name, want := range map[string]string{"go.mod": "module github.com/birdtable/skein/tools\n", "hatch.mod": "module x\n\ntool example.com/hatch\n", "hatch.sum": "sum\n"} {
		if got := textOf(t, filepath.Join(dir, name)); got != want {
			t.Errorf("%s holds %q, want %q", name, got, want)
		}
	}
	// a modfile with no .sum is read without one, and the last run's files are gone
	out.Reset()
	stale := filepath.Join(state, "gate", "toolmod", "gta", "stale.sum")
	if err := os.MkdirAll(filepath.Dir(stale), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(stale, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if code := toolmod(filepath.Join(tools, "gta.mod"), &lines{w: &out}, &lines{w: &errs}); code != 0 {
		t.Fatalf("toolmod with no .sum: exit %d: %s", code, errs.String())
	}
	if _, err := os.Stat(stale); !os.IsNotExist(err) {
		t.Errorf("the last run's files were kept: %v", err)
	}
	if code := toolmod(filepath.Join(tools, "missing.mod"), &lines{w: &out}, &lines{w: &errs}); code == 0 {
		t.Error("a modfile that is not there was not refused")
	}
}
