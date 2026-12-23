package roster_test

import (
	"fmt"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/birdtable/skein/internal/kernel/retired"
)

// asked counts the runs of the counting test in this process, so each run's
// rules are ones nothing has worked out before (go test -count).
var asked atomic.Int64 //nolint:gochecknoglobals // a run of the test in one process is told from the last

// A hundred agents that are given one list of denies cost one list's work,
// and a tree loaded again costs none: each rule's 0.6 names are worked out
// once in a process.
//
// What it costs when this fails: reading a fleet costs its agents times its
// rules, so a check takes most of a minute and the Engine whole cores.
func TestAHundredAgentsWithOneListCostOneListsWork(t *testing.T) { //nolint:paralleltest // serial: it reads the process's own count
	var agents, deny strings.Builder
	for i := range 100 {
		fmt.Fprintf(&agents, "many-%d = { kind = \"builder\", reports_to = \"hub\", repo = \"acme/shop\" }\n", i)
	}
	const rules = 40
	run := asked.Add(1)
	for i := range rules / 2 {
		fmt.Fprintf(&deny, "\"Bash(skein stop hundred-%d-%d*)\", \"Bash(*; prune hundred-%d-%d *)\",\n", run, i, run, i)
	}
	files := map[string]string{
		"skein.toml":            smallRoster + agents.String(),
		"kinds/orchestrator.md": "x\n",
		"kinds/builder.toml":    "deny = [\n" + deny.String() + "]\n",
	}
	read := func() int64 {
		before := retired.Worked()
		tr := mustTree(t, files)
		for i := range 100 {
			if e := resolve(t, tr, fmt.Sprintf("many-%d", i)); len(e.Deny) <= rules {
				t.Fatalf("many-%d is denied %d rules, want the %d and their 0.6 names", i, len(e.Deny), rules)
			}
		}
		return retired.Worked() - before
	}
	if n := read(); n != rules+1 { // each rule, and the list
		t.Errorf("the first reading worked out %d answers, want %d: each rule and the list, once", n, rules+1)
	}
	if n := read(); n != 0 {
		t.Errorf("the second reading worked out %d answers again, want none", n)
	}
}

// A deny without skein's name in it is no finding, whatever its * lets stand
// there, and is held under the 0.6 names as before; one that names an old
// command still is.
//
// What it costs when this fails: a person is told to change rules that say
// nothing of skein, and the finding that matters is lost among them.
func TestADenyThatNamesNothingOfSkeinIsNoFinding(t *testing.T) {
	t.Parallel()
	const open, old = "Bash(*; prune *)", "Bash(skein stop *)"
	tr := mustTree(t, map[string]string{
		"skein.toml":            smallRoster,
		"kinds/orchestrator.md": "x\n",
		"kinds/builder.toml":    "deny = [\"" + open + "\", \"" + old + "\"]\n",
	})
	var got []string
	for _, w := range tr.RenamedDenies() {
		got = append(got, w.Msg)
	}
	if len(got) != 1 || !strings.HasPrefix(got[0], "deny "+old+" names what 0.6 renamed") {
		t.Errorf("findings %q, want one, of %s", got, old)
	}
	held := false
	for _, d := range resolve(t, tr, "builder-2").Denies {
		held = held || d.Written == open
	}
	if !held {
		t.Errorf("%s is no longer held under the 0.6 names", open)
	}
}
