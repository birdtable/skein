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

	"github.com/birdtable/go-proc/proc"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// Two fleets' work in one process each reads its own variables, finds a
// program on its own PATH and hands a child its own list, and a context
// that carries none reads the process's.
//
// What it costs when this fails: one fleet's agents start with another's
// program, or in another's config home, signed in as its account.
func TestEachFleetsWorkReadsItsOwnEnvironment(t *testing.T) {
	tool := proc.LocalFileName("acme-tool")
	at := func() string {
		dir := isolate.TempDir(t)
		if err := os.WriteFile(filepath.Join(dir, tool), []byte("a program\n"), 0o700); err != nil {
			t.Fatal(err)
		}
		return dir
	}
	acme, tidy, own := at(), at(), at()
	t.Setenv("PATH", own)
	t.Setenv("CLAUDE_CONFIG_DIR", "/homes/own")
	processes := func() (string, error) { return exec.LookPath(tool) }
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
		if p, err := e.LookPath(tool, processes, exec.LookPath); err != nil || filepath.Dir(p) != c.dir {
			t.Errorf("%s: %s is at %q, %v, want it in %s", c.name, tool, p, err, c.dir)
		}
		if got := e.Get("CLAUDE_CONFIG_DIR"); got != c.home {
			t.Errorf("%s: the config home is %q, want %q", c.name, got, c.home)
		}
		if got := slices.Contains(e.List(), "CLAUDE_CONFIG_DIR=/homes/own"); got != (c.home == "/homes/own") {
			t.Errorf("%s: a child is handed the process's own config home: %v", c.name, got)
		}
	}
	if _, err := from(t, With(t.Context(), "", nil)).LookPath(tool, processes, exec.LookPath); !errors.Is(err, fs.ErrNotExist) {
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

// Over names what a Command's caller had set and unset over the environment
// its context carries, that one's folder kept, and leaves the process's as
// it was.
//
// What it costs when this fails: a Command starts an agent on a tmux server
// or in a config home its caller did not name, or changes the variable under
// another fleet's work.
func TestOverLaysACommandsVariablesOnTheEnvironmentCarried(t *testing.T) {
	t.Setenv("TMUX_TMPDIR", "/own")
	fleet := With(t.Context(), "/fleet", []string{"PATH=/fleet/bin", "TMUX_TMPDIR=/fleet/tmux", "KEPT=yes"})
	ctx, err := Over(fleet, map[string]string{"PATH": "/caller/bin", "TMUX_TMPDIR": ""})
	if err != nil {
		t.Fatal(err)
	}
	e := from(t, ctx)
	if want := []string{"KEPT=yes", "PATH=/caller/bin"}; !slices.Equal(e.List(), want) || e.Dir() != "/fleet" {
		t.Errorf("the Command runs in %q with %q, want /fleet with %q", e.Dir(), e.List(), want)
	}
	windows := With(t.Context(), "", []string{"Path=/fleet/bin", "Acme_Dir=/fleet/dir"})
	if ctx, err = Over(windows, map[string]string{"PATH": "", "ACME_DIR": "/caller/dir"}); err != nil {
		t.Fatal(err)
	}
	if got, want := from(t, ctx).List(), []string{"ACME_DIR=/caller/dir"}; !slices.Equal(got, want) {
		t.Errorf("over names written in another case the Command runs with %q, want %q", got, want)
	}
	own, err := Over(t.Context(), map[string]string{"TMUX_TMPDIR": "/caller"})
	if err != nil {
		t.Fatal(err)
	}
	if got := from(t, own).Get("TMUX_TMPDIR"); got != "/caller" || os.Getenv("TMUX_TMPDIR") != "/own" {
		t.Errorf("over the process's: the Command has %q and the process %q, want /caller and /own", got, os.Getenv("TMUX_TMPDIR"))
	}
	for _, bad := range []map[string]string{{"": "x"}, {"A=B": "x"}, {"A": "x\x00"}} {
		if _, err := Over(fleet, bad); err == nil {
			t.Errorf("Over took %q", bad)
		}
	}
	defer MustBeCarried()()
	if _, err := Over(t.Context(), nil); !errors.Is(err, ErrNotCarried) {
		t.Errorf("over no fleet's environment, in a process of several: %v", err)
	}
}

// Only hands a child the variables named that are set, and no other.
//
// What it costs when this fails: gh or git is handed a token of the fleet's
// it was never meant to hold.
func TestOnlyIsTheVariablesNamed(t *testing.T) {
	t.Parallel()
	e := from(t, With(t.Context(), "", []string{"PATH=/box/bin", "SECRET=x", "BAD=a\x00b"}))
	if got, want := e.Only("PATH", "UNSET", "BAD"), []string{"PATH=/box/bin"}; !slices.Equal(got, want) {
		t.Errorf("a child is handed %q, want %q", got, want)
	}
}

// A variable asked for in two spellings, as a proxy's is, is handed on once,
// as it is set, and both where the environment holds both.
//
// What it costs when this fails: on Windows, where the two are one variable,
// the child keeps the last spelling given it, not the one the person set.
func TestOnlyHandsOnAVariableOnceAsItIsSet(t *testing.T) {
	t.Parallel()
	asked := []string{"PATH", "HTTPS_PROXY", "https_proxy", "NO_PROXY", "no_proxy"}
	for name, c := range map[string]struct{ set, want []string }{
		"one of each":               {[]string{"Path=/box/bin", "HTTPS_PROXY=a", "no_proxy=b"}, []string{"PATH=/box/bin", "HTTPS_PROXY=a", "no_proxy=b"}},
		"both":                      {[]string{"HTTPS_PROXY=a", "https_proxy=b"}, []string{"HTTPS_PROXY=a", "https_proxy=b"}},
		"in neither spelling asked": {[]string{"Https_Proxy=a"}, []string{"HTTPS_PROXY=a"}},
	} {
		if got := from(t, With(t.Context(), "", c.set)).Only(asked...); !slices.Equal(got, c.want) {
			t.Errorf("%s: a child is handed %q, want %q", name, got, c.want)
		}
	}
}
