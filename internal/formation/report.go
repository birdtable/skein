package formation

// The roster's [report] table: how many of an agent's restarts and failed
// turns in the morning report's span flag it in the night in numbers.

// A Report is the roster's [report] table.
type Report struct {
	// RestartsFlag is how many restarts of one agent in the span flag it:
	// nil for DefaultRestartsFlag, 0 for no flag.
	RestartsFlag *int `toml:"restarts_flag"`
	// FailedTurnsFlag is how many failed turns of one agent in the span,
	// limits not counted, flag it: nil for DefaultFailedTurnsFlag, 0 for no
	// flag.
	FailedTurnsFlag *int `toml:"failed_turns_flag"`
}

// The defaults of [report], each key unset.
const (
	DefaultRestartsFlag    = 3
	DefaultFailedTurnsFlag = 3
)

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
