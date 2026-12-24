package main

import (
	"bufio"
	"bytes"
	"context"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/birdtable/go-files/confine"
	filewrite "github.com/birdtable/go-files/write"
	"github.com/birdtable/go-proc/proc"
	"github.com/birdtable/go-testkit"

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
	if code := tools(t.Context(), dir, []string{src}, &e); code != 0 {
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
	if code := tools(t.Context(), dir, []string{src}, &e); code != 0 {
		t.Fatalf("tools again: exit %d", code)
	}
	if after, err := os.Stat(dst); err != nil || !os.SameFile(before, after) {
		t.Error("a copy that held the same bytes was written again")
	}
	if err := os.WriteFile(src, []byte("two"), 0o600); err != nil {
		t.Fatal(err)
	}
	if code := tools(t.Context(), dir, []string{src}, &e); code != 0 {
		t.Fatalf("tools after a change: exit %d", code)
	}
	if after, err := os.Stat(dst); err != nil || os.SameFile(before, after) || textOf(t, dst) != "two" {
		t.Error("a changed tool was not copied in one rename")
	}
	if left, _ := filepath.Glob(filepath.Join(dir, ".hatch.*")); len(left) != 0 {
		t.Errorf("temp files left: %v", left)
	}
	if code := tools(t.Context(), dir, []string{filepath.Join(cache, "missing")}, &e); code == 0 {
		t.Error("a tool that is not there was not refused")
	}
}

// A tool is replaced while the old copy runs, and by several runs at once: each ends well, the
// new one is in place, and the old one runs on to its own end.
//
// What it costs when this fails: on Windows, which renames nothing over a program that runs, two
// members that start side by side after a tool's pin moved are red, "Access is denied", and the
// next run is green.
func TestAToolIsReplacedWhileItRuns(t *testing.T) {
	t.Parallel()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(self)
	if err != nil {
		t.Fatal(err)
	}
	cache, dir, name := isolate.TempDir(t), isolate.TempDir(t), proc.LocalFileName(heldTool)
	src, dst := filepath.Join(cache, name), filepath.Join(dir, name)
	if err := filewrite.File(dst, b, filewrite.Runnable()); err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithTimeout(t.Context(), time.Minute)
	defer stop()
	old := exec.CommandContext(ctx, dst) //nolint:gosec // this test binary, under the tool's name
	old.Env = testkit.Clean(os.Environ())
	in, err := old.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	out, err := old.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := old.Start(); err != nil {
		t.Fatal(err)
	}
	said := bufio.NewReader(out)
	if l, err := said.ReadString('\n'); err != nil || l != "up\n" {
		t.Fatalf("the tool said %q, %v", l, err)
	}
	if err := os.WriteFile(src, []byte("two"), 0o600); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for range 6 {
		wg.Go(func() {
			var buf bytes.Buffer
			if code := tools(t.Context(), dir, []string{src}, &lines{w: &buf}); code != 0 {
				t.Errorf("tools while the old copy runs: exit %d: %s", code, buf.String())
			}
		})
	}
	wg.Wait()
	if got := textOf(t, dst); got != "two" {
		t.Errorf("the copy holds %d bytes that are not the new tool's", len(got))
	}
	if err := in.Close(); err != nil {
		t.Error(err)
	}
	if l, err := said.ReadString('\n'); err != nil || l != "ended\n" {
		t.Errorf("the old tool said %q, %v, and did not run to its end", l, err)
	}
	if err := old.Wait(); err != nil {
		t.Errorf("the old tool: %v", err)
	}
	if err := os.WriteFile(src, []byte("three"), 0o600); err != nil {
		t.Fatal(err)
	}
	if code := tools(t.Context(), dir, []string{src}, &lines{w: io.Discard}); code != 0 || textOf(t, dst) != "three" {
		t.Errorf("tools once the old one ended: exit %d", code)
	}
	if left, err := filepath.Glob(filepath.Join(dir, "."+name+".*")); err != nil || len(left) != 0 {
		t.Errorf("files left beside the tool: %v, %v", left, err)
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
