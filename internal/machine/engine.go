package machine

// [engine]: whether the service manager starts the Engine again after it
// dies, and the pause it waits first. The Engine's unit holds both, as the
// command that writes the unit read them here. And the watchdog's bounds: a
// fleet's round that runs past round_limit ends its worker, which the
// Engine runs again, and a door that does not answer the Engine's own
// check, made every door_every, within door_limit ends the Engine, which
// its unit starts again; each leaves every goroutine's stack in its log.
// The worker_restart keys bound the Engine's own start again of a
// fleet's worker that ended, job_history_days is how long the Engine keeps
// skein job's runs, log_keep how many days of its log it keeps, read as it
// starts, and rest_after how long it goes unneeded before it stops itself.

import (
	"fmt"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// Engine is [engine]. Restart is "on-failure", the default, or "off".
// RestartPause is the one pause before each start again, 60s unless set.
// RoundLimit, DoorLimit and DoorEvery are the watchdog's, each a time in
// whole seconds, its default unless set.
//
// WorkerRestartMax, WorkerRestartWindow and WorkerRestartGap bound a
// fleet's worker that keeps ending: it runs again after the gap, doubled for
// each other end in the window, and one that ended WorkerRestartMax times in
// the window is held, said once, until its fleet is handed over again or the
// Engine starts again. 0 and "" for the defaults. JobHistoryDays is how
// many days of skein job's runs are kept, 90 unset.
// LogKeep is how many day files of its log the Engine keeps, today's
// among them, DefaultEngineLogKeep unless set.
//
// WorkerMemory and WorkerGC are what a fleet's worker holds its Go memory
// to (workermemory.go): its soft limit, which follows its live heap unless
// set, and the collector's GOGC percent, Go's own unless set.
//
// HTTPHook is the port on 127.0.0.1 a session's http hook asks the Engine
// at, no port and no listener unless set.
type Engine struct {
	Restart             string `toml:"restart"`
	RestartPause        string `toml:"restart_pause"`
	WorkerMemory        string `toml:"worker_memory"`
	WorkerGC            *int   `toml:"worker_gc"`
	WorkerProfile       string `toml:"worker_profile"`
	RoundLimit          string `toml:"round_limit"`
	DoorLimit           string `toml:"door_limit"`
	DoorEvery           string `toml:"door_every"`
	WorkerRestartMax    int    `toml:"worker_restart_max"`
	WorkerRestartWindow string `toml:"worker_restart_window"`
	WorkerRestartGap    string `toml:"worker_restart_gap"`
	JobHistoryDays      *int   `toml:"job_history_days"`
	LogKeep             *int   `toml:"log_keep"`
	SafetyRound         string `toml:"safety_round"`
	SilenceRead         string `toml:"silence_read"`
	AuditRead           string `toml:"audit_read"`
	RestAfter           string `toml:"rest_after"`
	HTTPHook            *int   `toml:"http_hook"`
}

// DefaultRestAfter is [engine] rest_after unset, long enough for the
// commands a person types in a row, and MinRestAfter the least check takes.
const (
	DefaultRestAfter = 5 * time.Minute
	MinRestAfter     = 10 * time.Second
)

// Rests is how long the Engine goes with nothing needing it before it stops
// itself, where no login unit started it.
func (e Engine) Rests() time.Duration { return orDefault(e.RestAfter, DefaultRestAfter) }

// SafetyOff is the value of [engine] silence_read and audit_read that turns
// that read off, and of safety_round that turns the safety round off: a
// fleet's rounds then run only on what the Engine is told, the roster or
// memory moving, and a timer.
const SafetyOff = "off"

// DefaultSafetyRound is the time between a fleet's safety rounds, the round
// that catches what no event told, and MinSafetyRound the least
// that check takes. The default stays a minute until the operator decides
// another.
const (
	DefaultSafetyRound = time.Minute
	MinSafetyRound     = 10 * time.Second
)

// SafetyRounds is the time between a fleet's safety rounds, 0 when
// safety_round is off, and set false where it is unset, so the roster's
// [sweep] every, DefaultSafetyRound unset, decides.
func (e Engine) SafetyRounds() (every time.Duration, set bool) {
	switch e.SafetyRound {
	case "":
		return DefaultSafetyRound, false
	case SafetyOff:
		return 0, true
	}
	return orDefault(e.SafetyRound, DefaultSafetyRound), true
}

// DefaultSilenceRead is how long a working agent goes unheard before the
// Engine reads it, and MinSilenceRead the least that check takes.
const (
	DefaultSilenceRead = 2 * time.Minute
	MinSilenceRead     = 10 * time.Second
)

// SilenceReads is [engine] silence_read: DefaultSilenceRead unset, and 0
// where it is off.
func (e Engine) SilenceReads() time.Duration {
	if e.SilenceRead == SafetyOff {
		return 0
	}
	return orDefault(e.SilenceRead, DefaultSilenceRead)
}

// DefaultAuditRead is the time between the Engine's audits of a fleet with
// a live session, and MinAuditRead the least that check takes.
const (
	DefaultAuditRead = 6 * time.Hour
	MinAuditRead     = time.Minute
)

// AuditReads is [engine] audit_read: DefaultAuditRead unset, and 0 where it
// is off.
func (e Engine) AuditReads() time.Duration {
	if e.AuditRead == SafetyOff {
		return 0
	}
	return orDefault(e.AuditRead, DefaultAuditRead)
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

// DefaultEngineLogKeep is [engine] log_keep where it is unset: a week.
const DefaultEngineLogKeep = 7

// LogKeepOr is [engine] log_keep, or DefaultEngineLogKeep where it is unset.
func (e Engine) LogKeepOr() int {
	if e.LogKeep == nil {
		return DefaultEngineLogKeep
	}
	return *e.LogKeep
}

// HTTPHookPort is [engine] http_hook, 0 where it is off.
func (e Engine) HTTPHookPort() int {
	if e.HTTPHook == nil {
		return 0
	}
	return *e.HTTPHook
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

// orOff is v, "" where it is SafetyOff, which needs no time read.
func orOff(v string) string {
	if v == SafetyOff {
		return ""
	}
	return v
}

// check is what is wrong with [engine], nil for none.
func (e Engine) check() []error {
	var errs []error
	if v := e.Restart; v != "" && v != RestartOnFailure && v != RestartOff {
		errs = append(errs, fmt.Errorf("engine.restart %q is not one of %s, %s", v, RestartOnFailure, RestartOff))
	}
	errs = append(errs, e.checkTimes()...)
	if n := e.HTTPHook; n != nil && (*n < 1024 || *n > 65535) {
		errs = append(errs, fmt.Errorf("engine.http_hook is %d, and it is a port from 1024 to 65535; leave it out for none", *n))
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
	if k := e.LogKeep; k != nil && *k < 1 {
		errs = append(errs, fmt.Errorf("engine.log_keep is %d, and 1 or more day files are kept", *k))
	}
	return append(errs, e.checkWorker()...)
}

// checkTimes is what is wrong with [engine]'s times that have a least.
func (e Engine) checkTimes() []error {
	var errs []error
	for _, t := range []struct {
		key, v, like string
		least        time.Duration
	}{
		{"restart_pause", e.RestartPause, "60s", MinRestartPause},
		{"round_limit", e.RoundLimit, "15m", MinRoundLimit},
		{"door_limit", e.DoorLimit, "30s", MinDoorLimit},
		{"door_every", e.DoorEvery, "1m", MinDoorEvery},
		{"rest_after", e.RestAfter, "5m", MinRestAfter},
		{"safety_round", orOff(e.SafetyRound), "10m, or off", MinSafetyRound},
		{"silence_read", orOff(e.SilenceRead), "2m, or off", MinSilenceRead},
		{"audit_read", orOff(e.AuditRead), "6h, or off", MinAuditRead},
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
