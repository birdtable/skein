package cmd

import (
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/plan"
)

// #240: a watch's round prints a line that states how things stay (the
// counts, a leave, a sleep whose process has exited, a warning) only when the
// round before did not, and what a round does every time it is planned. A
// watch of 100 rounds with nothing changed writes each such line once; a
// change writes its line in the round it happens. It fails against the
// printPlan that wrote all of them every round: 78k of one night's 83k lines.
//
// What it costs when this fails: the log the operator reads for what
// happened overnight is buried under the same two lines per agent per round.
func TestAWatchPrintsWhatStaysOnceAndWhatChangesWhenItChanges(t *testing.T) {
	down := plan.Action{Agent: "scout", Do: plan.Sleep, Reason: "on-demand, and " + plan.LeavesDown + "; skein agent start starts it"}
	stay := plan.Action{Agent: "hub", Do: plan.Leave, Reason: "running, busy"}
	steady := plan.Plan{Project: "acme", Actions: []plan.Action{stay, down}, Warnings: []string{"scout runs in bypassPermissions: no permission prompts"}}

	var before map[string]bool
	round := func(p plan.Plan) string {
		out, _ := capture(t, func() int { before = printPlanSince(con, p, before); return 0 })
		return out
	}

	first := round(steady)
	for _, want := range []string{"plan acme", "scout  on-demand", "leave", "bypassPermissions"} {
		if !strings.Contains(first, want) {
			t.Errorf("the first round lacks %q:\n%s", want, first)
		}
	}
	var rest string
	for range 100 {
		rest += round(steady)
	}
	if strings.TrimSpace(rest) != "" {
		t.Errorf("100 rounds with nothing changed printed again:\n%s", rest)
	}

	// an agent starts: its line, and the counts that changed, in that round
	started := steady
	started.Actions = append([]plan.Action{{Agent: "builder", Do: plan.Start, Reason: "not running"}}, steady.Actions...)
	got := round(started)
	if !strings.Contains(got, "builder  not running") || !strings.Contains(got, "1 to start") || strings.Contains(got, "bypassPermissions") || strings.Contains(got, "scout  on-demand") {
		t.Errorf("the round a start is planned in:\n%s", got)
	}
	// planned again the next round (it did not take), the start is said again
	if again := round(started); !strings.Contains(again, "builder  not running") {
		t.Errorf("a start planned twice was said once:\n%s", again)
	}
	// back to steady: the counts line is new again, the rest is not
	if back := round(steady); strings.Contains(back, "leave") || strings.Contains(back, "scout  on-demand") || !strings.Contains(back, "0 to start") {
		t.Errorf("back to the steady plan:\n%s", back)
	}
	// a new warning is its own line
	warned := steady
	warned.Warnings = append(append([]string{}, steady.Warnings...), "cross_session_inbound is missing")
	if w := round(warned); !strings.Contains(w, "cross_session_inbound") || strings.Contains(w, "bypassPermissions") {
		t.Errorf("a new warning:\n%s", w)
	}
	// a plan printed with nothing before it (a command, not a watch) prints all of it
	if all, _ := capture(t, func() int { printPlan(steady); return 0 }); !strings.Contains(all, "scout  on-demand") || !strings.Contains(all, "bypassPermissions") {
		t.Errorf("printPlan:\n%s", all)
	}
}
