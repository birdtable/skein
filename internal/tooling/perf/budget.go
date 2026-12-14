package perf

// The Engine's budget run, its arithmetic: what a round of the worker and
// each command the Engine served cost, at two sizes of one fleet, the
// table of it, and the limits it is held to. Counts are the same on every
// machine, and a ratio of two sizes on one machine cancels its speed, so
// neither is noise on a hosted runner. The run itself, a real skein-engine
// and worker on the fleet's database, is the acceptance case
// TestTheBudgetRunHoldsARoundAndEachCommand.

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
)

// The counts a Cost holds: the ledger's asks and the lines they handed
// back, the bytes allocated, and the Engine's calls into C.
const (
	LedgerAsks  = "ledger_asks"
	LedgerLines = "ledger_lines"
	AllocBytes  = "alloc_bytes"
	CgoCalls    = "cgo_calls"
)

// counts is the order the table prints them in.
func counts() []string { return []string{LedgerAsks, LedgerLines, AllocBytes, CgoCalls} }

// A Cost is what one thing the Engine does spent, the mean over its Runs:
// "round", a round of the worker, or a command it served ("status",
// "send", "up"). A count not read is absent, never 0 (R5).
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
			s, r := "unread", "-"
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
	if len(parts) == 0 {
		return "no limit"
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
