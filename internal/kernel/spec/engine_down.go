package spec

// What a command reads of a skein-engine that is down, without asking or
// starting it: how the service manager says it
// stopped, and the end of its log.

import (
	"strings"
	"time"
)

// The files in EngineSocketFolder that outlast the engine: its
// log, today's file, beside which the day log keeps the days before it; and
// the file its unit or the skein that started it sends its streams to,
// which holds only what the process printed before its log took them, or
// after, as a panic's trace; and the file that says how its last run ended,
// since only the Engine opens the database that holds its runs.
// EngineRestartFile is there while a planned restart is under way.
const (
	EngineLogFile     = "engine.log"
	EnginePanicFile   = "engine-panic.log"
	EngineStopFile    = "last-stop.json"
	EngineRestartFile = "restarting.json"
	EngineBeatEvery   = time.Minute // how often the engine says in its run that it is up
)

// EngineRestartMost is how long EngineRestartFile counts: the Engine it stops
// closes its databases, which can take tens of seconds, and its unit may
// pause a minute before the next start.
const EngineRestartMost = 2 * time.Minute

// EngineDayLogEnv is set, to "1", by whoever starts the Engine detached,
// its unit or skein, and sends the Engine's own streams to its day log in
// EngineSocketFolder as it starts. A run from a terminal, or a test's,
// keeps its streams.
const EngineDayLogEnv = "SKEIN_ENGINE_DAY_LOG"

// EngineStop is how the Engine's last run ended, as EngineStopFile keeps
// it: At and Reason, one of engine_runs' stop reasons, and After, the grace
// of a stop of its own. Reason is "" while a run goes on, and for good
// where it ended with no chance to say so; At is then when it started.
// Build is the build that ran, "" from a release before it was kept.
// Ending is the fleets whose workers a stop under way still waits for, and
// Within how long the Engine gives a worker to end; both are empty in a run
// that goes on or has ended. Cut is what an end that ran past its limit still
// waited for as the process was ended without it, "" for an end in time. Error
// is what an end that was asked for failed on, "" for one that did not.
// Restart is whether it was stopped to be started again and no Engine has come
// up since, which EngineRestartFile says and EngineStopFile does not hold.
type EngineStop struct {
	At     time.Time     `json:"at"`
	Reason string        `json:"reason,omitempty"`
	After  string        `json:"after,omitempty"`
	Build  string        `json:"build,omitempty"`
	Ending []string      `json:"ending,omitempty"`
	Within time.Duration `json:"within,omitempty"`
	Cut    string        `json:"cut,omitempty"`
	Error  string        `json:"error,omitempty"`

	Restart bool `json:"-"`
}

// AskedStop is whether reason, a run's stop reason, is an end that was asked
// for or was the Engine's own, after which its login unit leaves it stopped.
// A run that failed, or whose program was replaced, is started again.
func AskedStop(reason string) bool {
	return reason == EngineStopCommand || reason == EngineStopSignal || reason == EngineStopRested
}

// EngineTraces reads what a skein-engine left in skein's state folder.
type EngineTraces interface { //nolint:iface // port: the engine's client implements it and the command calls it, outside this package
	// LogTail is the last lines of its log, n at most, read back across its
	// day files, none where it has no log.
	LogTail(n int) ([]string, error)
	// Panics is the path of EnginePanicFile where it holds anything, ""
	// where it is empty or not there.
	Panics() (string, error)
	// LastStop is EngineStopFile, false where there is none: no Engine that
	// writes it has run here.
	LastStop() (EngineStop, bool, error)
	// Restarting is whether EngineRestartFile says, less than
	// EngineRestartMost before now, that the Engine is coming back.
	Restarting(now time.Time) bool
}

// The ways a stopped unit's last run ended.
const (
	EndedByPerson    = "stopped by you"
	EndedByRestart   = "stopped by a restart, and not up again"
	EndedOutOfMemory = "out of memory"
	EndedCrashed     = "crashed"
)

// Ended is how the job's last run ended: "" while it runs, or where the host
// does not say. A run that exited cleanly was told to stop, by a person or
// by the machine going down.
func (j ServiceJob) Ended() string {
	reason := strings.ToLower(j.Reason)
	switch {
	case j.Phase == PhaseStopped:
		return EndedByPerson
	case j.Phase != PhaseFailed:
		return ""
	case strings.Contains(reason, "oom"), strings.Contains(reason, "jetsam"), strings.Contains(reason, "memory"):
		return EndedOutOfMemory
	}
	return EndedCrashed
}

// EngineStarted is a start of the Engine's program by a command, where no
// service runs it: its process, and Ended, closed once that process has
// ended. nil is an end nobody watches for. Said is the line that says best why
// it ended, of those this run left, and the file it stands in, both "" where it
// left none; nil where nobody reads it.
type EngineStarted struct {
	PID   int
	Ended <-chan struct{}
	Said  func() (line, file string)
}
