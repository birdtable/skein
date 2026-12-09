package formation

import "time"

// A RunLogTable is the roster's [runlog] table: how `skein log now` writes
// a line to the team's run log through the forge.
type RunLogTable struct {
	// PushRetries is how many times a line that met the day's log moved by
	// another line is read and written again: nil for DefaultPushRetries.
	PushRetries *int `toml:"push_retries"`
}

// RunLogTry is the bound on one try of a run-log line: the read at the
// head, the write and, on the last, the read back.
const RunLogTry = 12 * time.Second

// DefaultPushRetries is [runlog] push_retries unset.
const DefaultPushRetries = 2

// MaxPushRetries is the most [runlog] push_retries may be: every try in
// the Engine's minute on a command (spec.EngineCommandBound).
const MaxPushRetries = 3

// PushRetries is how many times a run-log line is tried again.
func (f *Formation) PushRetries() int {
	if f.RunLog != nil && f.RunLog.PushRetries != nil {
		return *f.RunLog.PushRetries
	}
	return DefaultPushRetries
}

// RunLogBudget is the time a run-log line's tries take together, each
// RunLogTry: within the Engine's bound on a command.
func (f *Formation) RunLogBudget() time.Duration {
	return time.Duration(f.PushRetries()+1) * RunLogTry
}

// checkRunLog is [runlog]'s findings, each with its line.
func (f *Formation) checkRunLog(bad func(line int, format string, a ...any)) {
	if f.RunLog == nil || f.RunLog.PushRetries == nil {
		return
	}
	if n := *f.RunLog.PushRetries; n < 0 || n > MaxPushRetries {
		bad(f.line("runlog.push_retries"), "[runlog] push_retries %d is not 0 to %d: each try takes up to %s, and every one fits in the Engine's minute on a command", n, MaxPushRetries, RunLogTry)
	}
}
