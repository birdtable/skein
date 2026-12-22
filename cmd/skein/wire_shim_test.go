package main

import (
	"slices"
	"testing"
)

// skein started through its shim's link runs as skein forge, whatever the
// case of the suffix the link carries, and by any other name as itself.
//
// What it costs when this fails: a shim made as gh.EXE, the suffix of the
// binary it leads to, runs as skein, and the agent's gh call is refused as a
// command skein does not have.
func TestTheShimsLinkIsKnownByAnySpellingOfItsSuffix(t *testing.T) {
	t.Parallel()
	for name, shim := range map[string]bool{
		"gh": true, "/x/bin/gh": true, "gh.exe": true, "gh.EXE": true, "/x/bin/gh.Exe": true,
		"skein": false, "skein.exe": false, "gh.bat": false, "ghx.exe": false,
	} {
		want := []string{name, "pr", "list"}
		if shim {
			want = []string{name, "forge", "--", "pr", "list"}
		}
		if got := asShim([]string{name, "pr", "list"}); !slices.Equal(got, want) {
			t.Errorf("%s: %q, want %q", name, got, want)
		}
	}
	if got := asShim(nil); got != nil {
		t.Errorf("no args: %q", got)
	}
}
