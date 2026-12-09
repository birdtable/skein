package formation

// The roster's [sweep] table: how often the Engine's worker runs a round
// when nothing else asks for one, and whether that round starts again an
// on-demand agent that went down with its work unfinished.

import (
	"strings"
	"time"
)

// A Sweep is the roster's [sweep] table.
type Sweep struct {
	// Every is the longest the Engine's worker goes between rounds when
	// nothing changes: "" for DefaultSweepEvery.
	Every string `toml:"every"`
	// Restart is whether a round starts again an on-demand agent that went
	// down, by a crash or an exit of its own, with live work: an open
	// ticket or unsaved work in its folder. nil for DefaultSweepRestart.
	// One a person or a lead stopped, parked or stood down stays down.
	Restart *bool `toml:"restart"`
	// RestartAfter is the least time from such an agent's last start to its
	// restart, so one that ends as it starts is not started every round: ""
	// for DefaultRestartAfter.
	RestartAfter string `toml:"restart_after"`
}

// The defaults of [sweep], each key unset.
const (
	DefaultSweepEvery   = time.Minute
	DefaultSweepRestart = true
	DefaultRestartAfter = 30 * time.Minute
)

// The bounds of [sweep] every: below the least, rounds would run back to
// back and hold the fleet's turn; above the most, a held start would wait
// past its reset for an hour.
const (
	LeastSweepEvery = 10 * time.Second
	MostSweepEvery  = time.Hour
)

// SweepEvery is [sweep] every, or its default.
func (f *Formation) SweepEvery() time.Duration {
	if f.Sweep == nil || f.Sweep.Every == "" {
		return DefaultSweepEvery
	}
	d, err := time.ParseDuration(f.Sweep.Every)
	if err != nil {
		return DefaultSweepEvery
	}
	return d
}

// SweepRestart is whether a round starts again a down on-demand agent with
// live work, and the least time since its last start before it does.
func (f *Formation) SweepRestart() (bool, time.Duration) {
	on, after := DefaultSweepRestart, DefaultRestartAfter
	if f.Sweep == nil {
		return on, after
	}
	if f.Sweep.Restart != nil {
		on = *f.Sweep.Restart
	}
	if d, err := time.ParseDuration(f.Sweep.RestartAfter); err == nil && d > 0 {
		after = d
	}
	return on, after
}

// checkSweep is what is wrong with [sweep].
func (f *Formation) checkSweep(bad func(line int, format string, a ...any)) {
	if f.Sweep == nil {
		return
	}
	if s := f.Sweep.Every; s != "" {
		d, err := time.ParseDuration(s)
		switch {
		case err != nil || d <= 0:
			bad(f.line("sweep.every"), "[sweep] every %q is not a time like 30s or 5m", s)
		case d < LeastSweepEvery || d > MostSweepEvery:
			bad(f.line("sweep.every"), "[sweep] every %q is outside %s to %s", s, LeastSweepEvery, strings.TrimSuffix(MostSweepEvery.String(), "0m0s"))
		}
	}
	if s := f.Sweep.RestartAfter; s != "" {
		if d, err := time.ParseDuration(s); err != nil || d <= 0 {
			bad(f.line("sweep.restart_after"), "[sweep] restart_after %q is not a time like 30m or 2h", s)
		}
	}
}
