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
	known := map[string]bool{LedgerAsks: true, LedgerLines: true, AllocBytes: true, CgoCalls: true, Processes: true}
	for kind, by := range map[string]map[string]map[string]float64{"ratio": l.Ratio, "large": l.Large, "agents": l.Agents} {
		for what, counts := range by {
			if !strings.Contains(" round status send up park ", " "+what+" ") {
				t.Errorf("%s limit for %q, which the run does not measure", kind, what)
			}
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
