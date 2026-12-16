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
	// NoteHeldAfter is how long a note or an event may wait undelivered
	// before `skein report --check` counts it open: "" for
	// DefaultNoteHeldAfter.
	NoteHeldAfter string `toml:"note_held_after"`
	// NightMin is the shortest span `skein report --check` judges as a
	// night: "" for DefaultNightMin, "never" for any span.
	NightMin string `toml:"night_min"`
}

// DefaultWakeWithin is [report] wake_within unset, and MaxWakeWithin the
// most it may be: past it, a note delivered to a session already at work
// would read as the wake that started it.
const (
	DefaultWakeWithin    = time.Minute
	DefaultNoteHeldAfter = 15 * time.Minute
	DefaultNightMin      = 8 * time.Hour
	MaxWakeWithin        = 10 * time.Minute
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

// NoteHeldAfter is [report] note_held_after, or its default.
func (f *Formation) NoteHeldAfter() time.Duration {
	if f.Report != nil {
		if d, ok := ParseDuration(f.Report.NoteHeldAfter); ok && d > 0 {
			return d
		}
	}
	return DefaultNoteHeldAfter
}

// NightMin is [report] night_min, or its default; 0 for "never": any span.
func (f *Formation) NightMin() time.Duration {
	if f.Report != nil && f.Report.NightMin == Never {
		return 0
	}
	if f.Report != nil {
		if d, ok := ParseDuration(f.Report.NightMin); ok {
			return d
		}
	}
	return DefaultNightMin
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
	if v := f.Report.NoteHeldAfter; v != "" {
		if _, ok := ParseDuration(v); !ok {
			bad(f.line("report.note_held_after"), "[report] note_held_after %q is not a time above 0, like 15m", v)
		}
	}
	if v := f.Report.NightMin; v != "" && v != Never {
		if _, ok := ParseDuration(v); !ok {
			bad(f.line("report.night_min"), "[report] night_min %q is not a time like 8h, or never", v)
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

// AgentNames are the roster's agents' names, in roster order.
func (f *Formation) AgentNames() []string {
	names := make([]string, 0, len(f.Agents))
	for _, a := range f.Agents {
		names = append(names, a.Name)
	}
	return names
}
