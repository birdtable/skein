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
	// RestartMax, RestartWindow and RestartGap bound every restart of an
	// agent that went down, on-demand or not: after its second start in the
	// window its next restart waits RestartGap, doubled for each other start, and one
	// started RestartMax times in RestartWindow is held, its lead told
	// once, until skein start. 0 and "" for the defaults.
	RestartMax    int    `toml:"restart_max"`
	RestartWindow string `toml:"restart_window"`
	RestartGap    string `toml:"restart_gap"`
	// FeedFor is the longest a round reads the agents' transcripts for, to put
	// their calls and tokens in the record; what it leaves waits for the next
	// round, so a first round with weeks of transcripts holds nothing: ""
	// for DefaultFeedFor.
	FeedFor string `toml:"feed_for"`
}

// The defaults of [sweep], each key unset.
const (
	DefaultSweepEvery    = time.Minute
	DefaultSweepRestart  = true
	DefaultRestartAfter  = 30 * time.Minute
	DefaultRestartMax    = 5
	DefaultRestartWindow = 2 * time.Hour
	DefaultRestartGap    = time.Minute
	DefaultFeedFor       = 5 * time.Second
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

// RestartBound is the most starts of one agent in the window before it is
// held, the window, and the gap before its second start in it.
func (f *Formation) RestartBound() (most int, window, gap time.Duration) {
	most, window, gap = DefaultRestartMax, DefaultRestartWindow, DefaultRestartGap
	if f.Sweep == nil {
		return most, window, gap
	}
	if f.Sweep.RestartMax > 0 {
		most = f.Sweep.RestartMax
	}
	if d, err := time.ParseDuration(f.Sweep.RestartWindow); err == nil && d > 0 {
		window = d
	}
	if d, err := time.ParseDuration(f.Sweep.RestartGap); err == nil && d > 0 {
		gap = d
	}
	return most, window, gap
}

// FeedFor is [sweep] feed_for, or its default.
func (f *Formation) FeedFor() time.Duration {
	if f.Sweep != nil {
		if d, err := time.ParseDuration(f.Sweep.FeedFor); err == nil && d > 0 {
			return d
		}
	}
	return DefaultFeedFor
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
	for _, kv := range [][2]string{{"restart_after", f.Sweep.RestartAfter}, {"restart_window", f.Sweep.RestartWindow}, {"restart_gap", f.Sweep.RestartGap}, {"feed_for", f.Sweep.FeedFor}} {
		key, s := kv[0], kv[1]
		if d, err := time.ParseDuration(s); s != "" && (err != nil || d <= 0) {
			bad(f.line("sweep."+key), "[sweep] %s %q is not a time like 30m or 2h", key, s)
		}
	}
	if f.Sweep.RestartMax < 0 {
		bad(f.line("sweep.restart_max"), "[sweep] restart_max %d is not a count of starts, 1 or more", f.Sweep.RestartMax)
	}
}
