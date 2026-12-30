package wire

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/adapters/forge/github/shim"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// skein started through its shim's link runs as skein forge, and by any
// other name as itself. Where this system ends a program's file name on a
// suffix, the link is known by any case of it; elsewhere such a name is
// another program's.
//
// What it costs when this fails: a shim started as gh.EXE, on a system that
// names it so, runs as skein, and the agent's gh call is refused as a
// command skein does not have.
func TestTheShimsLinkIsKnownByAnySpellingOfItsSuffix(t *testing.T) {
	t.Parallel()
	suffix := strings.TrimPrefix(shim.Name(), shim.Program) // "" where a program's file name ends on none
	for name, through := range map[string]bool{
		"gh": true, "/x/bin/gh": true, "gh" + strings.ToLower(suffix): true, "gh" + strings.ToUpper(suffix): true, "/x/bin/gh" + strings.ToUpper(suffix): true,
		"skein": false, "skein" + suffix: false, "gh.other": false, "ghx" + suffix: false,
	} {
		want := []string{name, "pr", "list"}
		if through {
			want = []string{name, "forge", "--", "pr", "list"}
		}
		if got := AsShim([]string{name, "pr", "list"}); !slices.Equal(got, want) {
			t.Errorf("%s: %q, want %q", name, got, want)
		}
	}
	if got := AsShim(nil); got != nil {
		t.Errorf("no args: %q", got)
	}
}

// What an agent's gh api reads answered is kept in that agent's TMPDIR, and
// nowhere where the environment names no agent, or no fleet it is one of.
//
// What it costs when this fails: what a private repo answered lies in skein's
// state past the agent that asked, where every agent reads it.
func TestKeptReadsAreTheAgentsOwn(t *testing.T) {
	t.Parallel()
	d := paths.Dirs{State: filepath.Join(isolate.TempDir(t), "state")}
	for _, s := range []struct{ project, agent, want string }{
		{"acme", "hub", filepath.Join(d.State, "acme", "agents", "hub", "tmp", "gh-reads")},
		{"acme", "", ""},
		{"", "hub", ""},
		{"", "", ""},
	} {
		env := map[string]string{"SKEIN_PROJECT": s.project, "SKEIN_AGENT": s.agent}
		if got := keptReads(d, func(k string) string { return env[k] }); got != s.want {
			t.Errorf("agent %q of fleet %q keeps its reads in %q, want %q", s.agent, s.project, got, s.want)
		}
	}
	env := map[string]string{"SKEIN_PROJECT": "acme", "SKEIN_AGENT": "hub"}
	if got := keptReads(paths.Dirs{}, func(k string) string { return env[k] }); got != "" {
		t.Errorf("with no state folder reads are kept in %q", got)
	}
}

// A file is no terminal, and neither is the null device, which a check of a
// file's mode takes for one.
//
// What it costs when this fails: an agent's repeated gh api read, printed to
// a pipe or a file, is never asked by its version, and each one spends a call.
func TestAFileIsNoTerminal(t *testing.T) {
	t.Parallel()
	for _, name := range []string{filepath.Join(isolate.TempDir(t), "out"), os.DevNull} {
		f, err := os.OpenFile(name, os.O_RDWR|os.O_CREATE, 0o600)
		if err != nil {
			t.Fatal(err)
		}
		if isTerminal(f) {
			t.Errorf("%s reads as a terminal", name)
		}
		if err := f.Close(); err != nil {
			t.Error(err)
		}
	}
}
