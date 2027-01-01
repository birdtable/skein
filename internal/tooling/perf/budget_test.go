package perf

import (
	"strings"
	"testing"
)

// flat is a run whose round and commands cost the same at any history.
func flat(days int) Run {
	return Run{Agents: 40, Days: days, Costs: []Cost{
		{What: "round", Runs: 5, Counts: map[string]float64{LedgerAsks: 2, LedgerLines: 40, AllocBytes: 2 << 20}},
		{What: "status", Runs: 3, Counts: map[string]float64{AllocBytes: 1 << 20, CgoCalls: 30}},
	}}
}

// The budget run holds a round and each served command, as the ratio of
// its counts on a large history over a small one, to the limits: a reader
// made to walk every line, whose ledger lines a round grow with the
// history, fails, naming the round, the count, the ratio and its limit; a
// run that costs the same at both sizes passes; a count over its limit at
// the large size fails too; and a count with no limit is printed, not held.
//
// What it costs when this fails: a round that reads the whole history
// again passes the drain, and the Engine's cost grows with every day the
// fleet keeps, unseen until a person feels it.
func TestTheBudgetFailsAReaderThatWalksEveryLine(t *testing.T) {
	t.Parallel()
	limits := Limits{
		Ratio: map[string]map[string]float64{"round": {LedgerLines: 1.1, LedgerAsks: 1.1, AllocBytes: 1.1}, "status": {AllocBytes: 1.1}},
		Large: map[string]map[string]float64{"round": {LedgerAsks: 2}},
	}
	if got := Check(flat(3), flat(21), limits); len(got) != 0 {
		t.Errorf("a flat run failed: %q", got)
	}

	walks := flat(21)
	walks.Costs[0].Counts = map[string]float64{LedgerAsks: 2, LedgerLines: 40 * 7, AllocBytes: 2 << 20} // every line, a history 7 times as long
	got := Check(flat(3), walks, limits)
	if len(got) != 1 || !strings.Contains(got[0], "round ledger_lines: 7.00 times the small history's, over its limit of 1.10") {
		t.Errorf("a reader that walks every line: %q, want one line naming the round's ledger lines", got)
	}

	asks := flat(21)
	asks.Costs[0].Counts = map[string]float64{LedgerAsks: 3, LedgerLines: 40, AllocBytes: 2 << 20}
	got = Check(asks, asks, limits)
	if len(got) != 1 || !strings.Contains(got[0], "round ledger_asks: 3 at the large size, over its limit of 2") {
		t.Errorf("a round asking more than its limit: %q", got)
	}

	table := Table(flat(3), walks, limits)
	for _, want := range []string{"40 agents, 3 days", "40 agents, 21 days", "round", "status", "ledger_lines", "7.00", "cgo_calls", "no limit"} {
		if !strings.Contains(table, want) {
			t.Errorf("the table has no %q:\n%s", want, table)
		}
	}
}

// The limits the budget run is held to read from the file beside it, and
// every limit names a thing the run measures and a count it reads: a
// limit of a misspelled count would hold nothing.
func TestTheBudgetsLimitsNameWhatTheRunMeasures(t *testing.T) {
	t.Parallel()
	l, err := ReadLimits()
	if err != nil {
		t.Fatal(err)
	}
	var run Run
	for _, what := range []string{CostRound, CostStatus, CostSend, CostUp, CostJob, CostPark} {
		run.Costs = append(run.Costs, Cost{What: what})
	}
	for _, unheld := range Unheld(run, l) {
		t.Error(unheld)
	}
	run.Costs[1].What = "fleet" // a cost named by the command line's first word, as a rename left it
	if got := Unheld(run, Limits{Large: map[string]map[string]float64{CostRound: {}, CostStatus: {}}}); len(got) != 1 || !strings.Contains(got[0], `"status"`) {
		t.Errorf("a limit for a thing the run did not measure: %q, want status named", got)
	}
	known := map[string]bool{LedgerAsks: true, LedgerLines: true, AllocBytes: true, CgoCalls: true, Processes: true, LauncherCalls: true, GitReads: true}
	for kind, by := range map[string]map[string]map[string]float64{"ratio": l.Ratio, "large": l.Large, "agents": l.Agents, "each": l.Each} {
		for what, counts := range by {
			for c := range counts {
				if !known[c] {
					t.Errorf("%s limit of %s's %q, a count the run does not read", kind, what, c)
				}
			}
		}
	}
}

// The roster's growth is held as what a count costs each agent at many
// agents over few: a round that costs each agent the same passes, one whose
// agents each walk every agent fails, naming the count, the ratio and its
// limit, and the table says both sizes for one agent.
//
// What it costs when this fails: a round's allocation grows with the square
// of the roster, and a fleet of forty agents pays four times for each
// agent what a fleet of ten does, unseen by a ratio over the history.
func TestTheBudgetFailsARoundThatWalksEveryAgentForEachAgent(t *testing.T) {
	t.Parallel()
	limits := Limits{Agents: map[string]map[string]float64{"round": {AllocBytes: 1.2}}}
	at := func(agents int, bytes float64) Run {
		return Run{Agents: agents, Days: 1, Costs: []Cost{{What: "round", Runs: 1, Counts: map[string]float64{AllocBytes: bytes}}}}
	}
	if got := CheckAgents(at(10, 10<<20), at(40, 40<<20), limits); len(got) != 0 {
		t.Errorf("a round linear in the roster failed: %q", got)
	}
	got := CheckAgents(at(10, 10<<20), at(40, 160<<20), limits)
	if len(got) != 1 || !strings.Contains(got[0], "round alloc_bytes: 4.00 times as much for each agent at 40 agents as at 10, over its limit of 1.20") {
		t.Errorf("a round that is quadratic in the roster: %q", got)
	}
	table := AgentsTable(at(10, 10<<20), at(40, 160<<20), limits)
	for _, want := range []string{"10 agents against 40 agents", "alloc_bytes", "4.00", "ratio 1.20"} {
		if !strings.Contains(table, want) {
			t.Errorf("the table has no %q:\n%s", want, table)
		}
	}
}

// A round's processes are held as the ratio of a long history's over a
// short one's: a round that starts the same few at any history passes, and
// one that starts a git for each day it reads fails, naming the round, the
// count, the ratio and its limit, as budget.json holds it.
//
// What it costs when this fails: a round's processes grow unseen, as the
// fifteen to twenty-four git processes of 16 Dec's idle fleets did, and
// the budget run passes them.
func TestTheBudgetFailsARoundWhoseProcessesGrow(t *testing.T) {
	t.Parallel()
	l, err := ReadLimits()
	if err != nil {
		t.Fatal(err)
	}
	if _, held := l.Ratio["round"][Processes]; !held {
		t.Fatal("budget.json holds no ratio for a round's processes")
	}
	round := func(days int, processes float64) Run {
		return Run{Agents: 40, Days: days, Costs: []Cost{{What: "round", Runs: 5, Counts: map[string]float64{Processes: processes}}}}
	}
	if got := Check(round(3, 2), round(21, 2), l); len(got) != 0 {
		t.Errorf("a round of two processes at either history failed: %q", got)
	}
	got := Check(round(3, 2), round(21, 14), l)
	if len(got) != 1 || !strings.Contains(got[0], "round processes: 7.00 times the small history's, over its limit of 1.00") {
		t.Errorf("a round whose processes grow with the history: %q, want one line naming them", got)
	}
	if table := Table(round(3, 2), round(21, 2), l); !strings.Contains(table, "processes") {
		t.Errorf("the table has no processes:\n%s", table)
	}
}

// A command line's calls to the launcher and git's reads are counted from
// its trace, a line a call, and held at every size the run measures: a
// send that asks tmux once a clone fails at the small size too, naming the
// command, the count, the size and the limit; a stderr with no trace line
// is a count not read, absent and never 0, and holds nothing.
//
// What it costs when this fails: a send that runs a program once an agent
// or once a clone passes the drain, and a person's skein agent send on a fleet
// of forty takes seconds.
func TestTheBudgetHoldsACommandsLauncherCallsAndGitReadsAtEverySize(t *testing.T) {
	t.Parallel()
	trace := "trace engine GET /x 2ms\ntrace tmux list-sessions -F 4ms\nsent\ntrace git ls-tree 3ms\ntrace git status 1ms\ntrace superset terminals list 9ms\n"
	got := TraceCounts(trace)
	if got[LauncherCalls] != 2 || got[GitReads] != 2 || len(got) != 2 {
		t.Errorf("the trace's counts: %v, want 2 launcher calls and 2 git reads", got)
	}
	if got := TraceCounts("trace engine GET /x 2ms\n"); got[LauncherCalls] != 0 || got[GitReads] != 0 || len(got) != 2 {
		t.Errorf("a trace with no launcher call nor git read: %v, want both read as 0", got)
	}
	if got := TraceCounts("sent\n"); len(got) != 0 {
		t.Errorf("a stderr with no trace: %v, want nothing read", got)
	}

	limits := Limits{Each: map[string]map[string]float64{"send": {LauncherCalls: 2, GitReads: 0}}}
	at := func(agents, launcher, git float64) Run {
		return Run{Agents: int(agents), Days: 3, Costs: []Cost{{What: "send", Runs: 3, Counts: map[string]float64{LauncherCalls: launcher, GitReads: git}}}}
	}
	if got := CheckEach([]Run{at(10, 2, 0), at(40, 2, 0)}, limits); len(got) != 0 {
		t.Errorf("a send within its limits failed: %q", got)
	}
	got2 := CheckEach([]Run{at(10, 2, 0), at(40, 19, 35)}, limits)
	want := []string{"send launcher_calls: 19 at 40 agents, 3 days, over its limit of 2", "send git_reads: 35 at 40 agents, 3 days, over its limit of 0"}
	if strings.Join(got2, "\n") != strings.Join(want, "\n") {
		t.Errorf("a send that asks once a clone: %q, want %q", got2, want)
	}
	unread := Run{Agents: 40, Days: 3, Costs: []Cost{{What: "send", Runs: 3, Counts: map[string]float64{}}}}
	if got := CheckEach([]Run{unread}, limits); len(got) != 0 {
		t.Errorf("a send whose trace was not read: %q, want nothing held", got)
	}
	if table := Table(at(40, 2, 0), at(40, 2, 0), limits); !strings.Contains(table, "launcher_calls") || !strings.Contains(table, "each 2") {
		t.Errorf("the table says no launcher calls nor their limit:\n%s", table)
	}
}
