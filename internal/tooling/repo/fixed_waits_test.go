package repo

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// Every waitForTimeout under e2e/ is a line of e2e/fixed-waits.txt with the reason it cannot
// wait for the DOM, and every line there is still in the tree. A fixed wait before a read of
// what the page draws is the flake G-479 names: a loaded box outruns it. The ones left assert
// an absence or a state before an answer, and the list says so.
//
// What it costs when this fails: a fixed wait creeps back in before a read and the journeys
// fail one run in four at a load of 24, with nothing to say why, or the list names a wait
// that is gone and hides the next one.
func TestEveryFixedWaitInTheJourneysIsKeptWithItsReason(t *testing.T) {
	kept := keptWaits(t, filepath.Join("..", "..", ".."))
	found := map[string]int{}
	tree := repoTree(t)
	for _, rel := range filesIn(t, waitScript) {
		for i, l := range strings.Split(string(tree[rel].Data), "\n") {
			if l = strings.TrimSpace(l); !isFixedWait(l) {
				continue
			}
			key := rel + " | " + l
			if found[key]++; found[key] > kept[key] {
				t.Errorf("%s:%d is a fixed wait not in e2e/fixed-waits.txt: wait for the DOM it reads (until, in page/real.mjs), or list it with the reason it asserts an absence", rel, i+1)
			}
		}
	}
	var gone []string
	for k, n := range kept {
		if found[k] < n {
			gone = append(gone, k)
		}
	}
	sort.Strings(gone)
	for _, k := range gone {
		t.Errorf("e2e/fixed-waits.txt lists %q, which is no longer in the tree: delete the line", k)
	}
	if len(found) == 0 {
		t.Error("no fixed wait found under e2e/: the walk read nothing")
	}
}

// keptWaits are the lines of e2e/fixed-waits.txt as "file | line", each counted.
func keptWaits(t *testing.T, root string) map[string]int {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(root, "e2e", "fixed-waits.txt"))
	if err != nil {
		t.Fatal(err)
	}
	kept := map[string]int{}
	for _, l := range strings.Split(string(b), "\n") {
		if l = strings.TrimSpace(l); l == "" || strings.HasPrefix(l, "#") {
			continue
		}
		f := strings.SplitN(l, " | ", 3)
		if len(f) != 3 || strings.TrimSpace(f[2]) == "" {
			t.Errorf("fixed-waits.txt: %q is not file | line | why", l)
			continue
		}
		kept[f[0]+" | "+f[1]]++
	}
	return kept
}

// waitScript is a script under e2e/ the journeys run, leaving out the folders a run writes.
func waitScript(rel string) bool {
	if !strings.HasPrefix(rel, "e2e/") {
		return false
	}
	for _, skip := range []string{"/node_modules/", "/test-results/", "/playwright-report/"} {
		if strings.Contains(rel, skip) {
			return false
		}
	}
	ext := filepath.Ext(rel)
	return ext == ".mjs" || ext == ".js" || ext == ".ts"
}

// isFixedWait is a trimmed line that calls waitForTimeout and is no comment.
func isFixedWait(l string) bool {
	return strings.Contains(l, "waitForTimeout(") && !strings.HasPrefix(l, "//") && !strings.HasPrefix(l, "*")
}
