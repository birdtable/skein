package repo

// The core's roster names no key only Claude has (#1778): the five keys of Claude's own block, which #1777 moved
// into the adapter, and the names Claude's settings give them. The Go files of
// domain/roster and facts/roster, their internal packages too, are read for
// each as a whole word in a string literal, a struct tag included: a key
// reaches the roster's TOML only as a string, so a comment, or an identifier
// such as a word inside another, is not one. The count per file is held by a
// baseline of today's files that only shrinks, as the vendor words' is
// (ratchets_test.go): testdata/runtimekey-baseline.

import (
	"go/scanner"
	"go/token"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// runtimeKeyWord is a key of Claude's block as a whole word, in its own
// case: the five of internal/adapters/runtime/claude/block.go's Block
// constants, then the names Claude's settings give them, from the same
// adapter: crossSessionInbound (launch.go's SettingsFile),
// remoteControlAtStartup and disableRemoteControl (settings.go), and
// permissionMode (block.go, the sub-agents' key).
var runtimeKeyWord = regexp.MustCompile(`\b(` + strings.Join([]string{
	"permission_mode", "cross_session_inbound", "remote_control", "chrome", "plugins",
	"crossSessionInbound", "remoteControlAtStartup", "disableRemoteControl", "permissionMode",
}, "|") + `)\b`)

// rosterCode is a non-test Go file of the core's roster packages.
func rosterCode(rel string) bool {
	return goSource(rel) && (strings.HasPrefix(rel, "internal/domain/roster/") || strings.HasPrefix(rel, "internal/facts/roster/"))
}

// runtimeKeyUses is how many runtime keys src's string literals name.
func runtimeKeyUses(name string, src []byte) int {
	fset := token.NewFileSet()
	var s scanner.Scanner
	s.Init(fset.AddFile(name, -1, len(src)), src, nil, 0)
	n := 0
	for {
		_, tok, lit := s.Scan()
		if tok == token.EOF {
			return n
		}
		if tok == token.STRING {
			n += len(runtimeKeyWord.FindAllStringIndex(lit, -1))
		}
	}
}

// What it costs when this fails: the roster parses a key only Claude has
// again, and a second runtime's block can't hold its own.
func TestRosterNamesNoRuntimeKey(t *testing.T) {
	t.Parallel()
	tree := repoTree(t)
	files := filesIn(t, rosterCode)
	if len(files) == 0 {
		t.Fatal("no Go file of domain/roster or facts/roster, so this read nothing")
	}
	counts := map[string]int{}
	for _, p := range files {
		if n := runtimeKeyUses(p, tree[p].Data); n > 0 {
			counts[p] = n
		}
	}
	baseline, faults := readCounts("testdata/runtimekey-baseline")
	for _, f := range slices.Concat(faults, ratchetFaults("runtime keys", "testdata/runtimekey-baseline", counts, baseline)) {
		t.Error(f)
	}
	src := []byte("package x\n\n// chrome, in a comment, is no key.\nvar chromeOK = `toml:\"chrome\"`\nvar a, b = \"permission_modes\", \"crossSessionInbound\"\n")
	if n := runtimeKeyUses("x.go", src); n != 2 {
		t.Errorf("the scan finds %d runtime keys in the planted file, want 2: the tag's chrome and crossSessionInbound", n)
	}
}
