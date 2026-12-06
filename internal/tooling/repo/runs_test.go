package repo

import (
	"path/filepath"
	"testing"
)

// R8's judge is `hatch runs --rules gate/runs.txt` at the repo's pinned hatch
// (A-49, #3562), run through goCommand, so make check's test gate holds it.
// Its control, a planted go-proc start, is runs_machine_test.go's.
//
// What it costs when this fails: a package starts a program gate/runs.txt
// does not give it, or the rules name a start no package makes, and R8's
// list says something the tree does not do.
func TestHatchRunsHoldsTheTreeToGateRuns(t *testing.T) {
	t.Parallel()
	repo, err := filepath.Abs(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	mod := filepath.Join(repo, "tools", "hatch.mod")
	if _, err := goCommand(repo, "tool", "-modfile="+mod, "hatch", "runs", "--rules", filepath.Join(repo, "gate", "runs.txt"), "--root", repo); err != nil {
		t.Errorf("hatch runs --rules gate/runs.txt (R8): %v", err)
	}
}
