package cmd

import (
	"os"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/facts/roster/read"
)

// check refuses a budget's mode, naming its line and why: a budget warns and
// never stops, and stopping is a person's call. A roster whose [budgets]
// holds only limits and warn_at passes.
//
// What it costs when this fails: a roster that says mode = "refuse" passes
// check and believes skein will stop an agent it never stops.
func TestCheckRefusesABudgetsMode(t *testing.T) { //nolint:paralleltest // serial: newProject sets the environment
	p := newProject(t, strings.Replace(twoAgentsOnTmux(), "[agents]", "[budgets]\nper_run = { tokens = 2_000_000 }\nwarn_at = 90\n\n[agents]", 1))
	if out, code := capture(t, func() int { return Check(p.file) }); code != 0 {
		t.Fatalf("budgets with limits and warn_at: exit %d\n%s", code, out)
	}
	b, err := os.ReadFile(p.file)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p.file, []byte(strings.Replace(string(b), "per_run = { tokens = 2_000_000 }", "per_run = { tokens = 2_000_000, mode = \"refuse\" }", 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	out, code := capture(t, func() int { return Check(p.file) })
	if code == 0 || !strings.Contains(out, "budgets.per_run: "+read.NoMode) {
		t.Errorf("a budget's mode: exit %d\n%s", code, out)
	}
}
