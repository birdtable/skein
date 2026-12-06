package repo

// Hard rule 12 (7.7, R1): nothing changes without a plan and --apply. The
// sweep that holds it is a test in the acceptance suite, which runs the
// binary, so this row holds that the sweep is there: named, and reading the
// whole tree of commands from the binary's help rather than from a list.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func init() { //nolint:gochecknoinits // the table is filled by each rule's own file, so a ticket adds a file and edits none
	registerHardRule(hardRule{N: 12, Name: "no command with --apply writes without it", Holds: rule12Holds, Planted: rule12Planted})
}

// rule12Faults is what the sweep's source (src) lacks: its test, a read of the
// commands from help, and a comparison of the home before and after.
func rule12Faults(src string) []string {
	var out []string
	for _, need := range []string{
		"func TestEveryCommandWithApplyWritesNothingWithoutIt(",
		`"--help"`,
		"snapshot(t, skip, roots...)",
	} {
		if !strings.Contains(src, need) {
			out = append(out, "the dry-run sweep in internal/tooling/acceptance/dryrun_test.go lacks "+need+" (7.7 rule 12)")
		}
	}
	return out
}

// rule12Holds is rule 12 over the real sweep.
func rule12Holds(*testing.T) []string {
	b, err := os.ReadFile(filepath.Join("..", "acceptance", "dryrun_test.go"))
	if err != nil {
		return []string{"the dry-run sweep cannot be read: " + err.Error()}
	}
	return rule12Faults(string(b))
}

// rule12Planted is rule 12 over a sweep that lists its commands by hand and
// compares nothing.
func rule12Planted(*testing.T) []string {
	return rule12Faults("func TestSomeCommands(t *testing.T) { run(\"rename\") }")
}

// the sweep is in the acceptance suite, and its row reds a source
// that has no sweep, naming each part it lacks.
//
// What it costs when this fails: a dry run can write and no test over all of
// the commands says so, which is what R1 is for.
func TestRule12(t *testing.T) {
	for _, f := range rule12Holds(t) {
		t.Error(f)
	}
	if got := rule12Planted(t); len(got) != 3 {
		t.Errorf("the planted sweep lacks three parts, found %d: %q", len(got), got)
	}
}
