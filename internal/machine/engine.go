package machine

// [engine]: whether the service manager starts the Engine again after it
// dies, and the pause it waits first. The Engine's unit holds both, as the
// command that writes the unit read them here. The worker_restart keys
// bound the Engine's own start again of a fleet's worker that ended, and
// job_history_days is how long the Engine keeps skein job's runs.

import (
	"fmt"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// Engine is [engine]. Restart is "on-failure", the default, or "off".
// RestartPause is the one pause before each start again, 60s unless set.
//
// WorkerRestartMax, WorkerRestartWindow and WorkerRestartGap bound a
// fleet's worker that keeps ending: it runs again after the gap, doubled for
// each other end in the window, and one that ended WorkerRestartMax times in
// the window is held, said once, until its fleet is listed anew or the
// Engine starts again. 0 and "" for the defaults. JobHistoryDays is how
// many days of skein job's runs are kept, 90 unset.
type Engine struct {
	Restart             string `toml:"restart"`
	RestartPause        string `toml:"restart_pause"`
	WorkerRestartMax    int    `toml:"worker_restart_max"`
	WorkerRestartWindow string `toml:"worker_restart_window"`
	WorkerRestartGap    string `toml:"worker_restart_gap"`
	JobHistoryDays      *int   `toml:"job_history_days"`
}

// DefaultJobHistoryDays is [engine] job_history_days unset.
const DefaultJobHistoryDays = 90

// JobHistoryKeep is how long a job run is kept: [engine] job_history_days,
// DefaultJobHistoryDays unset or refused by check.
func (e Engine) JobHistoryKeep() time.Duration {
	days := DefaultJobHistoryDays
	if e.JobHistoryDays != nil && *e.JobHistoryDays >= 1 {
		days = *e.JobHistoryDays
	}
	return time.Duration(days) * 24 * time.Hour
}

// The worker bound's defaults: five ends in half an hour, the first pause
// ten seconds.
const (
	DefaultWorkerRestartMax    = 5
	DefaultWorkerRestartWindow = 30 * time.Minute
	DefaultWorkerRestartGap    = 10 * time.Second
)

// WorkerBound is the most ends of a fleet's worker in the window before it
// is held, the window, and the pause after its first end.
func (e Engine) WorkerBound() (most int, window, gap time.Duration) {
	most, window, gap = DefaultWorkerRestartMax, DefaultWorkerRestartWindow, DefaultWorkerRestartGap
	if e.WorkerRestartMax > 0 {
		most = e.WorkerRestartMax
	}
	if d, err := time.ParseDuration(e.WorkerRestartWindow); err == nil && d > 0 {
		window = d
	}
	if d, err := time.ParseDuration(e.WorkerRestartGap); err == nil && d > 0 {
		gap = d
	}
	return most, window, gap
}

// [engine] restart's values.
const (
	RestartOnFailure = "on-failure"
	RestartOff       = "off"
)

// MinRestartPause is the shortest pause: systemd stops starting a unit that
// starts more than five times in ten seconds, which this stays under.
const MinRestartPause = 5 * time.Second

// ServiceRestart is e as a unit takes it.
func (e Engine) ServiceRestart() spec.ServiceRestart {
	d, err := time.ParseDuration(e.RestartPause)
	if err != nil {
		d = 0 // unset; check refused any other
	}
	return spec.ServiceRestart{Off: e.Restart == RestartOff, Pause: d}
}

// check is what is wrong with [engine], nil for none.
func (e Engine) check() []error {
	var errs []error
	if v := e.Restart; v != "" && v != RestartOnFailure && v != RestartOff {
		errs = append(errs, fmt.Errorf("engine.restart %q is not one of %s, %s", v, RestartOnFailure, RestartOff))
	}
	if v := e.RestartPause; v != "" {
		if d, err := time.ParseDuration(v); err != nil || d < MinRestartPause || d%time.Second != 0 {
			errs = append(errs, fmt.Errorf("engine.restart_pause %q is not a time in whole seconds of %s or more, such as 60s", v, MinRestartPause))
		}
	}
	if n := e.JobHistoryDays; n != nil && *n < 1 {
		errs = append(errs, fmt.Errorf("engine.job_history_days is %d, and a job run is kept at least 1 day", *n))
	}
	if e.WorkerRestartMax < 0 {
		errs = append(errs, fmt.Errorf("engine.worker_restart_max %d is not a count of ends, 1 or more", e.WorkerRestartMax))
	}
	for _, k := range []struct{ key, v string }{{"worker_restart_window", e.WorkerRestartWindow}, {"worker_restart_gap", e.WorkerRestartGap}} {
		if d, err := time.ParseDuration(k.v); k.v != "" && (err != nil || d <= 0) {
			errs = append(errs, fmt.Errorf("engine.%s %q is not a time like 10s or 30m", k.key, k.v))
		}
	}
	return errs
}
