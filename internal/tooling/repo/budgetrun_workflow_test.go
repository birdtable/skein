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

// The hosted budget run counts what skein starts, its hooks and the processes
// that wait beside idle agents, at the size whose limits are held.
//
// What it costs when this fails: a hook that costs twice as much, or a history
// read again at each round, passes every hosted run.
func TestTheBudgetRunCountsWhatSkeinStarts(t *testing.T) {
	t.Parallel()
	b, err := os.ReadFile(filepath.Join(root(t), ".github", "workflows", "budget-run.yml"))
	if err != nil {
		t.Fatal(err)
	}
	said := strings.Join(strings.Fields(string(b)), " ")
	want := "SKEIN_BUDGET_SCALE=1 go test ./internal/tooling/acceptance -run '^TestTheStartedBudgetHoldsEveryProcess$' -count=1 -v -timeout 60m 2>&1 || red=$?;"
	if !strings.Contains(said, want) {
		t.Errorf("budget-run.yml does not run %q", want)
	}
}

// The hosted budget run measures the exit notice on its own Linux runner,
// after the marker, so it prints in the same summary, and a red one fails.
//
// What it costs when this fails: the exit notice's figures come from a
// machine nobody can run again.
func TestTheBudgetRunMeasuresTheExitNotice(t *testing.T) {
	t.Parallel()
	b, err := os.ReadFile(filepath.Join(root(t), ".github", "workflows", "budget-run.yml"))
	if err != nil {
		t.Fatal(err)
	}
	said := strings.Join(strings.Fields(string(b)), " ")
	want := "go test ./internal/tooling/perf -run '^TestTheExitNoticeTellsOfEachEnd$' -count=1 -v -timeout 10m 2>&1 || red=$?;"
	if !strings.Contains(said, want) {
		t.Errorf("budget-run.yml does not run %q", want)
	}
}

// The hosted budget run names each side's CPU in the table it keeps, since
// the ref and the base run on runners of their own and GitHub hands out more
// than one kind. The workflow says it, not the case, so a base from before
// the line says it too; and it says it after the first case, whose marker
// line is where the kept table starts.
//
// What it costs when this fails: a slower runner reads as a dearer Engine,
// and a CPU limit is raised, or a change blamed, for the machine.
func TestTheBudgetRunNamesEachSidesCPU(t *testing.T) {
	t.Parallel()
	b, err := os.ReadFile(filepath.Join(root(t), ".github", "workflows", "budget-run.yml"))
	if err != nil {
		t.Fatal(err)
	}
	said := strings.Join(strings.Fields(string(b)), " ")
	_, after, ran := strings.Cut(said, "-run '^TestTheBudgetRunHoldsARoundAndEachCommand$'")
	if !ran {
		t.Fatal("budget-run.yml does not run the case whose marker starts the table")
	}
	for _, want := range []string{
		"cpu=$(lscpu | sed -n 's/^ *Model name: *//p' | head -n 1);",
		`echo "runner CPU: ${cpu:-unread}, $(nproc) of them";`,
	} {
		if !strings.Contains(after, want) {
			t.Errorf("budget-run.yml does not run %q after the budget case, so its table does not say which CPU a side ran on", want)
		}
	}
}
