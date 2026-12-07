package main

import (
	"bufio"
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/adapters/engineclient"
	"github.com/birdtable/skein/internal/engine/host/door"
)

// program is the program as it is built, compiled once for the package.
var program = testkit.Build("cmd/skein-engine") //nolint:gochecknoglobals // one build per process

// built is the program run in a home of t's own, short enough for a socket's
// path, with a run folder of its own there, and that home.
func built(t *testing.T) (*testkit.Binary, string) {
	t.Helper()
	home := testkit.ShortDir(t)
	return program.Env("HOME="+home, "XDG_STATE_HOME="+filepath.Join(home, "s"), "XDG_CONFIG_HOME="+filepath.Join(home, "c"),
		"XDG_RUNTIME_DIR="+filepath.Join(home, "r")), home
}

// listening starts b and gives its socket's path from its first line, and
// the running program; a system that can't run it ends the test, saying why.
func listening(t *testing.T, ctx context.Context, b *testkit.Binary) (*testkit.Running, string) {
	t.Helper()
	p, err := b.Start(ctx)
	if err != nil {
		t.Fatal(err)
	}
	first := bufio.NewScanner(p.Stderr())
	if !first.Scan() || !strings.Contains(first.Text(), "skein-engine: listening at ") {
		r := p.Wait()
		if r.Code == 1 && (strings.Contains(r.Stderr, door.ErrNotHere.Error()) || strings.Contains(r.Stderr, "built without cgo")) {
			t.Skipf("it can't start on this system, and said why: %s", r.Stderr) //nolint:forbidigo // tests.admission.5: a system without a Unix socket or cgo refuses the start, and its line is what this holds
		}
		t.Fatalf("a bare start: code %d, and no listening line:\n%s", r.Code, r.Out())
	}
	return p, strings.TrimPrefix(first.Text(), "skein-engine: listening at ")
}

// The Engine alone chooses its socket's folder, from its own environment,
// and records the socket in the state folder: started with a temp folder
// of its own and no run folder, it listens in that temp folder, and a
// client in this process, whose temp folder is another, reaches it through
// the state folder alone.
//
// What it costs when this fails: every skein agent has a temp folder of its
// own, so an agent's command reads the Engine as down and starts it again,
// and a unit written from an agent's shell keeps a folder prune may empty.
func TestAClientWithAnotherTempFolderReachesTheEngine(t *testing.T) {
	t.Parallel()
	home := testkit.ShortDir(t)
	tmp := filepath.Join(home, "t")
	if err := os.Mkdir(tmp, 0o700); err != nil {
		t.Fatal(err)
	}
	b := program.Env("HOME="+home, "XDG_STATE_HOME="+filepath.Join(home, "s"), "XDG_CONFIG_HOME="+filepath.Join(home, "c"),
		"XDG_RUNTIME_DIR=", "TMPDIR="+tmp)
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	p, addr := listening(t, ctx, b)
	resolved, err := filepath.EvalSymlinks(tmp) // the door answers with its folder's real path
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(addr, resolved+string(filepath.Separator)) {
		t.Errorf("it listened at %s, not in its own temp folder %s", addr, resolved)
	}
	if err := engineclient.At(filepath.Join(home, "s", "skein")).Up(ctx); err != nil {
		t.Errorf("a client with another temp folder: %v, want the Engine up", err)
	}
	if err := p.Interrupt(); err != nil {
		t.Fatal(err)
	}
	if r := p.Wait(); r.Code != 0 {
		t.Errorf("a signal: code %d, want 0:\n%s", r.Code, r.Out())
	}
}

// The program as a person runs it, through main and go-console, where the
// tests of run never reach: an argument is refused with its line and code 2,
// and a bare start listens, and stops on a signal with code 0, its socket
// gone.
//
// What it costs when this fails: skein-engine ends 1 and says nothing,
// whatever it is given, and nobody can tell why it is not up.
func TestTheProgramSaysWhatItDoesWhenRun(t *testing.T) {
	t.Parallel()
	b, home := built(t)
	r := b.Run("foo")
	if r.Code != 2 || !strings.Contains(r.Stderr, "skein-engine: takes no arguments") {
		t.Errorf("skein-engine foo: code %d, want 2 with its line:\n%s", r.Code, r.Out())
	}
	if _, err := os.Stat(filepath.Join(home, "s")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("an argument refused made the state folder: %v", err)
	}

	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	p, addr := listening(t, ctx, b)
	if err := p.Interrupt(); err != nil {
		t.Fatal(err)
	}
	if r := p.Wait(); r.Code != 0 || !strings.Contains(r.Stderr, "skein-engine: stopped") {
		t.Errorf("a signal: code %d, want 0 and its stopped line:\n%s", r.Code, r.Out())
	}
	if want := filepath.Join(door.Folder, door.Name); !strings.HasSuffix(addr, want) {
		t.Errorf("it listened at %s, not at its run folder's %s", addr, want)
	}
	if _, err := os.Stat(addr); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the socket outlived the stop: %v", err)
	}
}
