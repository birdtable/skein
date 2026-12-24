package wire

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/birdtable/skein/internal/adapters/forge/github/shim"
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
	suffixed := shim.Name() != shim.Program
	for name, through := range map[string]bool{
		"gh": true, "/x/bin/gh": true, "gh.exe": suffixed, "gh.EXE": suffixed, "/x/bin/gh.Exe": suffixed,
		"skein": false, "skein.exe": false, "gh.bat": false, "ghx.exe": false,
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
