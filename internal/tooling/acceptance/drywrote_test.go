package acceptance

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/plan"
)

// trees is tree of each of roots, each file by its whole path.
func trees(t *testing.T, roots ...string) map[string]string {
	t.Helper()
	all := map[string]string{}
	for _, root := range roots {
		for p, sum := range tree(t, root) {
			all[filepath.Join(root, p)] = sum
		}
	}
	return all
}

// dryWrote is what a dry run wrote, from the files before it and after and
// the fleet's run log before it and after: each file that changed, came or
// went but the databases, which the Engine's one writer keeps and a kept
// fleet's rounds write on their own at any time, and each run log line that
// is not a round's. A write of the run's own lands in a file or, through
// the Engine, in a line.
func dryWrote(before, after map[string]string, ledBefore, ledAfter string) []string {
	var wrote []string
	for p, sum := range after {
		if before[p] != sum && !engineOwn(p) {
			wrote = append(wrote, p)
		}
	}
	for p := range before {
		if _, ok := after[p]; !ok && !engineOwn(p) {
			wrote = append(wrote, "removed "+p)
		}
	}
	seen := map[string]bool{}
	for l := range strings.SplitSeq(ledBefore, "\n") {
		seen[l] = true
	}
	for l := range strings.SplitSeq(ledAfter, "\n") {
		if l != "" && !seen[l] && !strings.Contains(l, `"by":"`+plan.BySkein+`"`) {
			wrote = append(wrote, "run log: "+l)
		}
	}
	slices.Sort(wrote)
	return wrote
}

// engineOwn is whether p is a database the Engine's one writer keeps.
func engineOwn(p string) bool {
	return strings.HasSuffix(p, ".duckdb") || strings.HasSuffix(p, ".duckdb.wal")
}

// dryWrote names a file the run wrote or removed and a run log line it
// wrote, and nothing of what a kept fleet's rounds write beside it: the
// databases and the rounds' own lines.
//
// What it costs when this fails: a dry stop, plan or park passes though it
// writes, or fails on a round of the Engine's that ran beside it.
func TestDryWroteIsTheRunsOwnWritesAlone(t *testing.T) {
	t.Parallel()
	before := map[string]string{"_machine/machine.duckdb.wal": "a", "tidy/fleet.duckdb": "a", "tidy/builder/standdown.json": "a", "tidy/spool/1.json": "a"}
	round := `{"action":"watch","by":"` + plan.BySkein + `"}`
	rounds := map[string]string{"_machine/machine.duckdb.wal": "b", "tidy/fleet.duckdb": "b", "tidy/builder/standdown.json": "a", "tidy/spool/1.json": "a"}
	if got := dryWrote(before, rounds, "", round+"\n"+round+"\n"); len(got) != 0 {
		t.Errorf("the rounds' writes alone: %v, want none", got)
	}
	own := map[string]string{"_machine/machine.duckdb.wal": "a", "tidy/fleet.duckdb": "a", "tidy/builder/standdown.json": "b", "tidy/builder/wake": "c"}
	asked := `{"action":"requested","agent":"builder"}`
	want := []string{"removed tidy/spool/1.json", "run log: " + asked, "tidy/builder/standdown.json", "tidy/builder/wake"}
	if got := dryWrote(before, own, round+"\n", round+"\n"+asked+"\n"); !slices.Equal(got, want) {
		t.Errorf("the run's own writes: %v, want %v", got, want)
	}
}
