package perf

// The Engine's budget run, its arithmetic: what a round of the worker and
// each command the Engine served cost, at two sizes of one fleet, the
// table of it, and the limits it is held to. Counts are the same on every
// machine, and a ratio of two sizes on one machine cancels its speed, so
// neither is noise on a hosted runner. The run itself, a real skein-engine
// on the fleet's database, is the acceptance case
// TestTheBudgetRunHoldsARoundAndEachCommand.

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
)

// The counts a Cost holds: the ledger's asks and the lines they handed
// back, the bytes allocated, the Engine's calls into C and the processes a
// round started (git, a launcher, the runtime's list). Of a command line,
// too, the calls its own process
// made to the launcher, tmux or Superset, and git's reads, as its trace
// says them (TraceCounts).
const (
	LedgerAsks    = "ledger_asks"
	LedgerLines   = "ledger_lines"
	AllocBytes    = "alloc_bytes"
	CgoCalls      = "cgo_calls"
	Processes     = "processes"
	LauncherCalls = "launcher_calls"
	GitReads      = "git_reads"
)

// counts is the order the table prints them in.
func counts() []string {
	return []string{LedgerAsks, LedgerLines, AllocBytes, CgoCalls, Processes, LauncherCalls, GitReads}
}

// What the run measures, by the name its limits have in budget.json: a
// round of the worker, and each command the Engine served. They are names
// of their own, not the command line's words, so a command's rename leaves
// its limits held.
const (
	CostRound  = "round"
	CostStatus = "status" // skein fleet show
	CostSend   = "send"
	CostUp     = "up"  // skein fleet start that changes nothing
	CostJob    = "job" // the start of a skein job
	CostPark   = "park"
)

// Unheld is each limit of l on a thing r did not measure, which holds
// nothing.
func Unheld(r Run, l Limits) []string {
	var out []string
	for kind, by := range map[string]map[string]map[string]float64{"ratio": l.Ratio, "large": l.Large, "agents": l.Agents, "each": l.Each} {
		for what := range by {
			if !slices.ContainsFunc(r.Costs, func(c Cost) bool { return c.What == what }) {
				out = append(out, fmt.Sprintf("%s limit for %q, which the run did not measure", kind, what))
			}
		}
	}
	slices.Sort(out)
	return out
}

// A Cost is what one thing the Engine does spent, the mean over its Runs,
// What one of the Cost names above. A count not read is absent, never 0
// (R5).
type Cost struct {
	What   string
	Runs   int
	Counts map[string]float64
}

// A Run is a budget run's costs at one size of the fleet.
type Run struct {
	Agents, Days int
	Costs        []Cost
}

// Limits are what a budget run is held to, by what was measured and its
// count: Ratio, the most the count at the large size may be over the small;
// Large, the most it may be at the large size. A limit only falls; a count
// with none is printed and not held.
type Limits struct {
	Ratio map[string]map[string]float64 `json:"ratio"`
	Large map[string]map[string]float64 `json:"large"`
	// Agents is the most a count's mean for one agent may be over at the
	// many-agent size over the few-agent one (CheckAgents): the cost of an
	// agent growing with the roster.
	Agents map[string]map[string]float64 `json:"agents"`
	// Each is the most a count may be at every size the run measures, the
	// small one too (CheckEach): the programs a command line runs, which no
	// history grows, so a run at any size holds them.
	Each map[string]map[string]float64 `json:"each"`
}

//go:embed budget.json
var limitsFile []byte

// ReadLimits is the limits in budget.json, beside this file.
func ReadLimits() (Limits, error) {
	var l Limits
	if err := json.Unmarshal(limitsFile, &l); err != nil {
		return Limits{}, fmt.Errorf("perf: budget.json: %w", err)
	}
	return l, nil
}

// Check is each limit large breaks against small, one line each, in the
// table's order: none is a pass.
func Check(small, large Run, l Limits) []string {
	var out []string
	for _, c := range large.Costs {
		was := costOf(small, c.What)
		for _, n := range counts() {
			v, ok := c.Counts[n]
			if !ok {
				continue
			}
			if most, held := l.Large[c.What][n]; held && v > most {
				out = append(out, fmt.Sprintf("%s %s: %s at the large size, over its limit of %s", c.What, n, num(v), num(most)))
			}
			r, rated := ratio(was, n, v)
			if most, held := l.Ratio[c.What][n]; held && rated && r > most {
				out = append(out, fmt.Sprintf("%s %s: %.2f times the small history's, over its limit of %.2f", c.What, n, r, most))
			}
		}
	}
	return out
}

// CheckEach is each limit of l.Each a run breaks, at any size, one line
// each: none is a pass.
func CheckEach(runs []Run, l Limits) []string {
	var out []string
	for _, r := range runs {
		for _, c := range r.Costs {
			for _, n := range counts() {
				v, ok := c.Counts[n]
				if most, held := l.Each[c.What][n]; held && ok && v > most {
					out = append(out, fmt.Sprintf("%s %s: %s at %d agents, %d days, over its limit of %s", c.What, n, num(v), r.Agents, r.Days, num(most)))
				}
			}
		}
	}
	return out
}

// TraceCounts is a command line's launcher calls and git reads, from what
// it wrote on stderr with its trace on (runcost.TraceEnv): a line a call,
// "trace tmux ...", "trace superset ..." or "trace git ...". A stderr with
// no trace line at all is a trace not read, and its counts are absent,
// never 0 (R5).
func TraceCounts(stderr string) map[string]float64 {
	out := map[string]float64{LauncherCalls: 0, GitReads: 0}
	traced := false
	for line := range strings.Lines(stderr) {
		what, ok := strings.CutPrefix(line, "trace ")
		if !ok {
			continue
		}
		traced = true
		switch {
		case strings.HasPrefix(what, "tmux "), strings.HasPrefix(what, "superset "):
			out[LauncherCalls]++
		case strings.HasPrefix(what, "git "):
			out[GitReads]++
		}
	}
	if !traced {
		return map[string]float64{}
	}
	return out
}

// Table is small and large side by side, a row for each count of each
// thing measured: its value at each size, their ratio and its limits.
func Table(small, large Run, l Limits) string {
	var b strings.Builder
	fmt.Fprintf(&b, "budget run: %d agents, %d days against %d agents, %d days\n", small.Agents, small.Days, large.Agents, large.Days)
	fmt.Fprintf(&b, "%-8s %-13s %14s %14s %8s  %s\n", "what", "count", "small", "large", "ratio", "limit")
	for _, c := range large.Costs {
		was := costOf(small, c.What)
		for _, n := range counts() {
			v, ok := c.Counts[n]
			if !ok {
				continue
			}
			s, r := unreadCell, "-"
			if was != nil {
				if w, read := was.Counts[n]; read {
					s = num(w)
				}
			}
			if x, rated := ratio(was, n, v); rated {
				r = fmt.Sprintf("%.2f", x)
			}
			fmt.Fprintf(&b, "%-8s %-13s %14s %14s %8s  %s\n", c.What, n, s, num(v), r, limitOf(l, c.What, n))
		}
	}
	return b.String()
}

// costOf is run's cost of what, nil where it measured none.
func costOf(run Run, what string) *Cost {
	i := slices.IndexFunc(run.Costs, func(c Cost) bool { return c.What == what })
	if i < 0 {
		return nil
	}
	return &run.Costs[i]
}

// ratio is v over was's count n, where was read one: a count of 0 at the
// small size is a ratio of 1 when the large is 0 too, and none otherwise.
func ratio(was *Cost, n string, v float64) (float64, bool) {
	if was == nil {
		return 0, false
	}
	w, ok := was.Counts[n]
	switch {
	case !ok:
		return 0, false
	case w == 0 && v == 0:
		return 1, true
	case w == 0:
		return 0, false
	}
	return v / w, true
}

// limitOf is what and n's limits as the table says them.
func limitOf(l Limits, what, n string) string {
	var parts []string
	if r, ok := l.Ratio[what][n]; ok {
		parts = append(parts, fmt.Sprintf("ratio %.2f", r))
	}
	if m, ok := l.Large[what][n]; ok {
		parts = append(parts, "large "+num(m))
	}
	if m, ok := l.Each[what][n]; ok {
		parts = append(parts, "each "+num(m))
	}
	if len(parts) == 0 {
		return noLimitCell
	}
	return strings.Join(parts, ", ")
}

// num is v as the table prints a count: whole, or to two places where it
// is a mean with a fraction.
func num(v float64) string {
	if v == float64(int64(v)) {
		return fmt.Sprintf("%d", int64(v))
	}
	return fmt.Sprintf("%.2f", v)
}

// perAgent is a Cost's count n for one agent of a run of agents, where it
// was read.
func perAgent(c *Cost, n string, agents int) (float64, bool) {
	if c == nil || agents <= 0 {
		return 0, false
	}
	v, ok := c.Counts[n]
	return v / float64(agents), ok
}

// agentRatio is what many's count n costs each agent over what few's does,
// where both read one: 1 is a cost that grows only as the roster does.
func agentRatio(few, many Run, what, n string) (float64, bool) {
	f, ok := perAgent(costOf(few, what), n, few.Agents)
	m, okm := perAgent(costOf(many, what), n, many.Agents)
	if !ok || !okm || f == 0 {
		return 0, false
	}
	return m / f, true
}

// CheckAgents is each limit of l.Agents many breaks against few, one line
// each: a count that costs each agent more as the roster grows, because
// something in it walks every agent for each agent.
func CheckAgents(few, many Run, l Limits) []string {
	var out []string
	for _, c := range many.Costs {
		for _, n := range counts() {
			most, held := l.Agents[c.What][n]
			if r, rated := agentRatio(few, many, c.What, n); held && rated && r > most {
				out = append(out, fmt.Sprintf("%s %s: %.2f times as much for each agent at %d agents as at %d, over its limit of %.2f", c.What, n, r, many.Agents, few.Agents, most))
			}
		}
	}
	return out
}

// AgentsTable is few and many side by side, each count for one agent, the
// ratio of the two and its limit: the table of the roster's growth.
func AgentsTable(few, many Run, l Limits) string {
	var b strings.Builder
	fmt.Fprintf(&b, "budget run, roster growth: %d agents against %d agents, %d days each, a count for one agent\n", few.Agents, many.Agents, many.Days)
	fmt.Fprintf(&b, "%-8s %-13s %14s %14s %8s  %s\n", "what", "count", "few", "many", "ratio", "limit")
	for _, c := range many.Costs {
		for _, n := range counts() {
			m, ok := perAgent(&c, n, many.Agents)
			if !ok {
				continue
			}
			f, fok := perAgent(costOf(few, c.What), n, few.Agents)
			fs, r, limit := unreadCell, "-", noLimitCell
			if fok {
				fs = num(f)
			}
			if x, rated := agentRatio(few, many, c.What, n); rated {
				r = fmt.Sprintf("%.2f", x)
			}
			if most, held := l.Agents[c.What][n]; held {
				limit = fmt.Sprintf("ratio %.2f", most)
			}
			fmt.Fprintf(&b, "%-8s %-13s %14s %14s %8s  %s\n", c.What, n, fs, num(m), r, limit)
		}
	}
	return b.String()
}
