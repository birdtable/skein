package formation

// The roster's [report] table: how the morning report reads what happened
// over its window, and how many of an agent's restarts and failed turns in
// it flag the agent in the night in numbers.

import "time"

// A Report is the roster's [report] table.
type Report struct {
	// WakeWithin is how near to a session's start a note's delivery is for
	// the note to have woken it: "" for DefaultWakeWithin.
	WakeWithin string `toml:"wake_within"`
	// RestartsFlag is how many restarts of one agent in the span flag it:
	// nil for DefaultRestartsFlag, 0 for no flag.
	RestartsFlag *int `toml:"restarts_flag"`
	// FailedTurnsFlag is how many failed turns of one agent in the span,
	// limits not counted, flag it: nil for DefaultFailedTurnsFlag, 0 for no
	// flag.
	FailedTurnsFlag *int `toml:"failed_turns_flag"`
}

// DefaultWakeWithin is [report] wake_within unset, and MaxWakeWithin the
// most it may be: past it, a note delivered to a session already at work
// would read as the wake that started it.
const (
	DefaultWakeWithin = time.Minute
	MaxWakeWithin     = 10 * time.Minute
)

// The defaults of [report]'s flags, each key unset.
const (
	DefaultRestartsFlag    = 3
	DefaultFailedTurnsFlag = 3
)

// WakeWithin is how near to a session's start a note's delivery is for the
// morning report to count the note as the wake that started it.
func (f *Formation) WakeWithin() time.Duration {
	if f.Report == nil {
		return DefaultWakeWithin
	}
	if d, ok := ParseDuration(f.Report.WakeWithin); ok {
		return d
	}
	return DefaultWakeWithin
}

// ReportFlags are [report] restarts_flag and failed_turns_flag, or their
// defaults; 0 is no flag.
func (f *Formation) ReportFlags() (restarts, failedTurns int) {
	restarts, failedTurns = DefaultRestartsFlag, DefaultFailedTurnsFlag
	if f.Report == nil {
		return restarts, failedTurns
	}
	if n := f.Report.RestartsFlag; n != nil {
		restarts = max(*n, 0)
	}
	if n := f.Report.FailedTurnsFlag; n != nil {
		failedTurns = max(*n, 0)
	}
	return restarts, failedTurns
}

// checkReport is what is wrong with [report].
func (f *Formation) checkReport(bad func(line int, format string, a ...any)) {
	if f.Report == nil {
		return
	}
	if w := f.Report.WakeWithin; w != "" {
		if d, ok := ParseDuration(w); !ok || d > MaxWakeWithin {
			bad(f.line("report.wake_within"), "[report] wake_within %q is not a time like 1m or 90s, at most %s", w, MaxWakeWithin)
		}
	}
	for _, k := range []struct {
		key string
		n   *int
		def int
	}{{"restarts_flag", f.Report.RestartsFlag, DefaultRestartsFlag}, {"failed_turns_flag", f.Report.FailedTurnsFlag, DefaultFailedTurnsFlag}} {
		if k.n != nil && *k.n < 0 {
			bad(f.line("report."+k.key), "[report] %s %d is below 0: 0 flags nothing, and leaving it out is %d", k.key, *k.n, k.def)
		}
	}
}
