package repo

import (
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// The browser runs start the binary built from the tree with a state folder
// of their own, never the machine's: make page-tests through e2e/page,
// the journeys through e2e/lib/stand-in.mjs, and make smoke, parity and
// screens through e2e/lib/view-run.mjs. A run that hands the binary the
// machine's XDG_STATE_HOME opens the machine's index and migrates it to the
// branch's schema, which the skein installed then refuses as newer and
// reads around, and reads the machine's ledger into it.
//
// What it costs when this fails: a make verify of a branch leaves the
// operator's installed skein reading every transcript whole.
func TestTheBrowserRunsStartTheBinaryWithAStateOfTheirOwn(t *testing.T) {
	tree := repoTree(t)
	starts := regexp.MustCompile(`join\(ROOT, 'skein'\)`)
	var found []string
	for _, rel := range filesIn(t, func(rel string) bool {
		if !strings.HasPrefix(rel, "e2e/") && !strings.HasPrefix(rel, "site/") {
			return false
		}
		for _, skip := range []string{"node_modules", "dist", "test-results", "playwright-report", "parity-report"} {
			if slices.Contains(strings.Split(rel, "/"), skip) {
				return false
			}
		}
		switch filepath.Ext(rel) {
		case ".mjs", ".js", ".ts":
			return true
		}
		return false
	}) {
		b := tree[rel].Data
		if !starts.Match(b) {
			continue
		}
		found = append(found, rel)
		if !strings.Contains(string(b), "XDG_STATE_HOME:") {
			t.Errorf("%s starts the binary with the machine's state folder: set XDG_STATE_HOME to one of its own", rel)
		}
	}
	for _, f := range []string{"e2e/lib/stand-in.mjs", "e2e/lib/view-run.mjs", "e2e/page/machine.mjs"} {
		if !slices.Contains(found, f) {
			t.Errorf("%s is not found starting the binary: the pattern no longer reads the browser runs (found %q)", f, found)
		}
	}
}
