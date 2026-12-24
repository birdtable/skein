package wire

import (
	"slices"
	"testing"

	"github.com/birdtable/skein/internal/adapters/forge/github/shim"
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
