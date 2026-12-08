package machine

// [engine]: whether the service manager starts the Engine again after it
// dies, and the pause it waits first. The Engine's unit holds both, as the
// command that writes the unit read them here. And how many days of its log
// the Engine keeps, which it reads here as it starts.

import (
	"fmt"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// Engine is [engine]. Restart is "on-failure", the default, or "off".
// RestartPause is the one pause before each start again, 60s unless set.
// LogKeep is how many day files of its log the Engine keeps, today's
// among them, DefaultEngineLogKeep unless set.
type Engine struct {
	Restart      string `toml:"restart"`
	RestartPause string `toml:"restart_pause"`
	LogKeep      *int   `toml:"log_keep"`
}

// DefaultEngineLogKeep is [engine] log_keep where it is unset: a week.
const DefaultEngineLogKeep = 7

// LogKeepOr is [engine] log_keep, or DefaultEngineLogKeep where it is unset.
func (e Engine) LogKeepOr() int {
	if e.LogKeep == nil {
		return DefaultEngineLogKeep
	}
	return *e.LogKeep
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
	if k := e.LogKeep; k != nil && *k < 1 {
		errs = append(errs, fmt.Errorf("engine.log_keep is %d, and 1 or more day files are kept", *k))
	}
	return errs
}
