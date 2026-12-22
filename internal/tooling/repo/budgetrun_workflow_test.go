package repo

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The hosted budget run prints the silent table and holds its limits, which it
// does only over the ten minutes SKEIN_BUDGET_SCALE=1 gives, whatever sizes the
// budget's own table is run at. The two cases run one after the other, so
// neither measures the other's load.
//
// What it costs when this fails: a quiet fleet that starts to work or wake
// passes every hosted run, since no run reads the silent limits.
func TestTheBudgetRunRunsTheSilentBudgetAndHoldsIt(t *testing.T) {
	t.Parallel()
	b, err := os.ReadFile(filepath.Join(root(t), ".github", "workflows", "budget-run.yml"))
	if err != nil {
		t.Fatal(err)
	}
	wf := strings.Join(strings.Fields(string(b)), " ")
	for _, want := range []string{
		"SKEIN_BUDGET_SCALE=1 go test ./internal/tooling/acceptance -run '^TestTheSilentBudgetHoldsAQuietFleet$'",
		"-run '^TestTheBudgetRunHoldsARoundAndEachCommand$'",
		"exit $red",
		"end: ''",
	} {
		if !strings.Contains(wf, want) {
			t.Errorf("budget-run.yml lacks %q", want)
		}
	}
}
