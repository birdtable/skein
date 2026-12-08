package machine

// [engine]: whether the service manager starts the Engine again after it
// dies, and the pause it waits first. The Engine's unit holds both, as the
// command that writes the unit read them here. And the watchdog's bounds: a
// fleet's round that runs past round_limit ends its worker, which the
// Engine runs again, and a door that does not answer the Engine's own
// check, made every door_every, within door_limit ends the Engine, which
// its unit starts again; each leaves every goroutine's stack in its log.

import (
	"fmt"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// Engine is [engine]. Restart is "on-failure", the default, or "off".
// RestartPause is the one pause before each start again, 60s unless set.
// RoundLimit, DoorLimit and DoorEvery are the watchdog's, each a time in
// whole seconds, its default unless set.
type Engine struct {
	Restart      string `toml:"restart"`
	RestartPause string `toml:"restart_pause"`
	RoundLimit   string `toml:"round_limit"`
	DoorLimit    string `toml:"door_limit"`
	DoorEvery    string `toml:"door_every"`
}

// The watchdog's defaults and floors. A round reads every agent and
// applies its plan, which takes seconds and, on a loaded machine, minutes;
// fifteen is past any that ends. The door answers "are you up" at once, so
// thirty seconds is a door that does not answer.
const (
	DefaultRoundLimit = 15 * time.Minute
	MinRoundLimit     = time.Minute
	DefaultDoorLimit  = 30 * time.Second
	MinDoorLimit      = 5 * time.Second
	DefaultDoorEvery  = time.Minute
	MinDoorEvery      = 10 * time.Second
)

// Rounds is the longest a fleet's round runs before its worker ends.
func (e Engine) Rounds() time.Duration { return orDefault(e.RoundLimit, DefaultRoundLimit) }

// Door is how long the Engine's own check of its door waits, and how often
// it is made.
func (e Engine) Door() (limit, every time.Duration) {
	return orDefault(e.DoorLimit, DefaultDoorLimit), orDefault(e.DoorEvery, DefaultDoorEvery)
}

// orDefault is v as a time, def where it is unset; check refused any other.
func orDefault(v string, def time.Duration) time.Duration {
	if d, err := time.ParseDuration(v); err == nil {
		return d
	}
	return def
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
	for _, t := range []struct {
		key, v, like string
		least        time.Duration
	}{
		{"restart_pause", e.RestartPause, "60s", MinRestartPause},
		{"round_limit", e.RoundLimit, "15m", MinRoundLimit},
		{"door_limit", e.DoorLimit, "30s", MinDoorLimit},
		{"door_every", e.DoorEvery, "1m", MinDoorEvery},
	} {
		if t.v == "" {
			continue
		}
		if d, err := time.ParseDuration(t.v); err != nil || d < t.least || d%time.Second != 0 {
			errs = append(errs, fmt.Errorf("engine.%s %q is not a time in whole seconds of %s or more, such as %s", t.key, t.v, t.least, t.like))
		}
	}
	return errs
}
