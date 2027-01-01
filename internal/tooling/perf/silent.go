package perf

// The silent budget, its arithmetic: what a quiet fleet costs while nothing
// happens in it, as figures each held to a limit, with the silent design's
// target printed beside the limit (its "Gates"). A limit starts at what
// today's build measures and only falls, as budget.json's do; the target is
// where the moves of v0.5 take it. The run itself, a real skein-engine
// and its skein-database on a quiet fleet, is the acceptance case
// TestTheSilentBudgetHoldsAQuietFleet; the controls that each figure goes
// red on its planted regression are this package's tests.

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"strings"
)

// The silent figures: CPU as a percent of one core over the window, and
// the process's context switches a second, each a wake-up of it.
const (
	SilentCPU     = "cpu_core_pct"
	SilentWakeups = "wakeups_per_s"
)

// silentUnits is each figure's unit, as the table prints it, in the table's
// order: a figure the run measures has one.
var silentUnits = []struct{ figure, unit string }{ //nolint:gochecknoglobals // the figures' order and units, read only
	{SilentCPU, "% of a core"},
	{SilentWakeups, "a second"},
	{SilentMemory, "MB"},
	{SilentMemoryIdle, "MB"},
	{SilentCallsPre, "processes a call"},
	{SilentCallsPost, "processes a call"},
	{SilentRows, "rows an hour"},
}

// The cells a table of perf's prints for a figure not read and for one
// held to no limit, the budget run's and the silent budget's alike, and for
// one whose limit is by CPU and has none for this run's.
const (
	unreadCell  = "unread"
	noLimitCell = "no limit"
	notHeldCell = "not held"
)

// unitOf is figure's unit, and whether the run measures it.
func unitOf(figure string) (string, bool) {
	switch figure { // the started budget's alone
	case StartedLate:
		return "calls", true
	case StartedP95, StartedP99:
		return "ms", true
	}
	for _, u := range silentUnits {
		if u.figure == figure {
			return u.unit, true
		}
	}
	return "", false
}

// A Figure is one silent figure of one process, Of: "engine" or
// "database", or the fleet's own where it is not one process's. Value is what was measured
// where Read; a figure not read says why in Unread, and is never 0 (R5).
type Figure struct {
	Name   string
	Of     string
	Value  float64
	Read   bool
	Unread string
}

// A SilentLimit is what one figure of one process is held to: Limit, the
// most it may measure, which only falls; and Target, the design's figure,
// printed beside it and held to nothing. A figure with no Limit is printed
// and not held.
//
// A figure that moves with the machine has a limit for each CPU it was read
// on instead, ByCPU, by the model's name as RunnerCPU gives it. On picks the
// run's own, CPU, into Limit.
type SilentLimit struct {
	Limit  *float64           `json:"limit,omitempty"`
	ByCPU  map[string]float64 `json:"limit_by_cpu,omitempty"`
	Target *float64           `json:"target,omitempty"`
	CPU    string             `json:"-"`
}

// notHeld is why a limit by CPU holds nothing in this run, "" where it does,
// and for a figure whose limit is not by CPU.
func (l SilentLimit) notHeld() string {
	switch {
	case l.Limit != nil || l.ByCPU == nil:
		return ""
	case l.CPU == "":
		return "the runner's CPU was not read, and the limit is by CPU"
	}
	return "no limit for the runner's CPU, " + l.CPU
}

// SilentLimits are the silent budget's limits, by figure, then by whose. A
// figure has one number, and it holds only on the hosted Linux run, the
// run that sets and holds the limits; a reading on macOS or on another
// machine prints beside its target and is not held (the limits are Linux's
// numbers, as RSS and Pss differ between systems).
type SilentLimits map[string]map[string]SilentLimit

//go:embed silent.json
var silentFile []byte

// ReadSilentLimits is the limits in silent.json, beside this file.
func ReadSilentLimits() (SilentLimits, error) {
	var l SilentLimits
	if err := json.Unmarshal(silentFile, &l); err != nil {
		return nil, fmt.Errorf("perf: silent.json: %w", err)
	}
	return l, nil
}

// On is l as a run on cpu is held to it: each limit by CPU is that model's,
// and none where the model has none or cpu is "", not read. Every other limit
// is the same on any CPU.
func (l SilentLimits) On(cpu string) SilentLimits {
	out := SilentLimits{}
	for figure, by := range l {
		out[figure] = map[string]SilentLimit{}
		for of, lim := range by {
			if lim.ByCPU != nil {
				lim.CPU, lim.Limit = cpu, nil
				if most, ok := lim.ByCPU[cpu]; ok {
					lim.Limit = &most
				}
			}
			out[figure][of] = lim
		}
	}
	return out
}

// RunnerCPU is the CPU's model in what lscpu printed, as the hosted run's
// "runner CPU:" line names it, "" where it says none.
func RunnerCPU(lscpu string) string {
	for line := range strings.Lines(lscpu) {
		if name, ok := strings.CutPrefix(strings.TrimSpace(line), "Model name:"); ok {
			return strings.TrimSpace(name)
		}
	}
	return ""
}

// anyTable is the rows' limit of each table silent.json does not name, so a
// table that starts to grow is over a limit nobody had to write.
const anyTable = "*"

// held is what f is held to, a SilentLimit of nothing where it is not held.
func (l SilentLimits) held(f Figure) SilentLimit {
	by := l[f.Name]
	if v, ok := by[f.Of]; ok || f.Name != SilentRows {
		return v
	}
	return by[anyTable]
}

// CheckSilent is each limit measured breaks, one line each, in measured's
// order: none is a pass. A figure over its limit breaks it; so does a figure
// not read that has a limit, since a read that fails would otherwise hold
// nothing; so does a limit by CPU where the CPU was not read; and so does a
// limit no figure measured answers, which holds nothing either. A CPU that was
// read and has no limit breaks none: SilentTable says the figure is not held.
func CheckSilent(measured []Figure, limits SilentLimits) []string {
	var out []string
	seen := map[[2]string]bool{}
	for _, f := range measured {
		seen[[2]string{f.Name, f.Of}] = true
		l := limits.held(f)
		most := l.Limit
		switch {
		case most == nil && l.ByCPU != nil && l.CPU == "":
			out = append(out, fmt.Sprintf("%s %s: %s", f.Of, f.Name, l.notHeld()))
		case most == nil:
		case !f.Read:
			out = append(out, fmt.Sprintf("%s %s: unread (%s), and its limit of %s holds nothing unread", f.Of, f.Name, f.Unread, figureNum(*most)))
		case f.Value > *most:
			unit, _ := unitOf(f.Name)
			out = append(out, fmt.Sprintf("%s %s: %s %s, over its limit of %s", f.Of, f.Name, figureNum(f.Value), unit, figureNum(*most)))
		}
	}
	missed := func(figure string) {
		for of, l := range limits[figure] {
			if l.Limit != nil && of != anyTable && !seen[[2]string{figure, of}] {
				out = append(out, fmt.Sprintf("%s %s: a limit of %s, and the run measured no such figure", of, figure, figureNum(*l.Limit)))
			}
		}
	}
	for _, u := range silentUnits {
		missed(u.figure)
	}
	missed(StartedLate)
	missed(StartedP95)
	missed(StartedP99)
	return out
}

// SilentTable is the measured figures, a row each: what was measured, its
// limit and its target, or why it was not read, or not held on this run's CPU.
// what names the run.
func SilentTable(what string, measured []Figure, limits SilentLimits) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s\n", what)
	fmt.Fprintf(&b, "%-14s %-8s %12s %10s %10s  %s\n", "figure", "of", "measured", "limit", "target", "unit")
	for _, f := range measured {
		l := limits.held(f)
		unit, _ := unitOf(f.Name)
		v, none := unreadCell, noLimitCell
		if f.Read {
			v = figureNum(f.Value)
		}
		why := l.notHeld()
		if why != "" {
			none = notHeldCell
		}
		fmt.Fprintf(&b, "%-14s %-8s %12s %10s %10s  %s", f.Name, f.Of, v, orNone(l.Limit, none), orNone(l.Target, "-"), unit)
		if !f.Read {
			fmt.Fprintf(&b, "  (%s)", f.Unread)
		}
		if why != "" {
			fmt.Fprintf(&b, "  (%s: %s)", notHeldCell, why)
		}
		b.WriteString("\n")
	}
	return b.String()
}

// orNone is v as the table prints it, or none where it is not set.
func orNone(v *float64, none string) string {
	if v == nil {
		return none
	}
	return figureNum(*v)
}

// figureNum is v as the table prints a figure: four significant places,
// since a CPU share at rest is a small fraction of a percent.
func figureNum(v float64) string { return fmt.Sprintf("%.4g", v) }
