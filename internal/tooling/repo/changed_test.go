package repo

import (
	"os"
	"strings"
	"testing"
)

// repoChanged names the file holding the paths a branch push changes, one a
// line. The gate's repo-checks member sets it on a branch push only, so a full
// push, task verify and the drain's hosted run leave it unset and every rule
// below reads the whole tree.
const repoChanged = "SKEIN_REPO_CHANGED"

// changedScope is the set of paths a rule reads on a branch push, or nil when
// the rule reads the whole tree. A set that is named but cannot be read fails
// the test, never reads as empty: a scope that reads nothing would pass blind.
func changedScope(t *testing.T) map[string]bool {
	t.Helper()
	p := os.Getenv(repoChanged)
	if p == "" {
		return nil
	}
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatalf("%s names %s, which cannot be read: %v", repoChanged, p, err)
	}
	return scopeOf(string(b))
}

// scopeOf reads a changed list into a set; a list of no path is an empty set, not nil.
func scopeOf(list string) map[string]bool {
	set := map[string]bool{}
	for l := range strings.SplitSeq(list, "\n") {
		if l = strings.TrimSpace(l); l != "" {
			set[l] = true
		}
	}
	return set
}

// inScope is whether a rule scoped to set reads the path.
func inScope(set map[string]bool, p string) bool { return set == nil || set[p] }
