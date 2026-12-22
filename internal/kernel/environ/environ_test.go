package environ

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"

	"github.com/birdtable/skein/internal/tooling/isolate"
)

// Two fleets' work in one process each reads its own variables, finds a
// program on its own PATH and hands a child its own list, and a context
// that carries none reads the process's.
//
// What it costs when this fails: one fleet's agents start with another's
// program, or in another's config home, signed in as its account.
func TestEachFleetsWorkReadsItsOwnEnvironment(t *testing.T) {
	const tool = "acme-tool.exe" // a name every system takes as a program's
	at := func() string {
		dir := isolate.TempDir(t)
		if err := os.WriteFile(filepath.Join(dir, tool), []byte("#!/bin/sh\n"), 0o700); err != nil {
			t.Fatal(err)
		}
		return dir
	}
	acme, tidy, own := at(), at(), at()
	t.Setenv("PATH", own)
	t.Setenv("CLAUDE_CONFIG_DIR", "/homes/own")
	for _, c := range []struct {
		name string
		ctx  context.Context
		dir  string
		home string
	}{
		{"acme", With(t.Context(), "", []string{"PATH=" + acme, "CLAUDE_CONFIG_DIR=/homes/acme"}), acme, "/homes/acme"},
		{"tidy", With(t.Context(), "", []string{"Path=relative" + string(filepath.ListSeparator) + tidy}), tidy, ""},
		{"none carried", t.Context(), own, "/homes/own"},
	} {
		e := from(t, c.ctx)
		if p, err := e.LookPath(tool, exec.LookPath); err != nil || filepath.Dir(p) != c.dir {
			t.Errorf("%s: %s is at %q, %v, want it in %s", c.name, tool, p, err, c.dir)
		}
		if got := e.Get("CLAUDE_CONFIG_DIR"); got != c.home {
			t.Errorf("%s: the config home is %q, want %q", c.name, got, c.home)
		}
		if got := slices.Contains(e.List(), "CLAUDE_CONFIG_DIR=/homes/own"); got != (c.home == "/homes/own") {
			t.Errorf("%s: a child is handed the process's own config home: %v", c.name, got)
		}
	}
	if _, err := from(t, With(t.Context(), "", nil)).LookPath(tool, exec.LookPath); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("a fleet with no PATH finds a program: %v", err)
	}
	if v, ok := from(t, With(t.Context(), "", []string{"A=1", "A=2"})).Lookup("A"); v != "2" || !ok {
		t.Errorf("a variable named twice reads %q, want the last, as a child reads it", v)
	}
}

// from is From where an environment has to be read.
func from(t *testing.T, ctx context.Context) Env {
	t.Helper()
	e, err := From(ctx)
	if err != nil {
		t.Fatal(err)
	}
	return e
}
