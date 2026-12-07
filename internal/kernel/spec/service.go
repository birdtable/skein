package spec

import (
	"context"
	"time"
)

// A Service is the host that brings the Engine back after a reboot and
// keeps it running: launchd's user domain on macOS, systemd's user manager
// on Linux, through go-proc/service. cmd/skein wires one in; the
// commands reach it only through this. Its verbs are what they mean on
// every system, never one tool's words. It runs what its unit says, and the
// unit half is its own file format: the plist launchd reads, or a systemd
// unit.
type Service interface {
	// EngineLabel is the Engine's unit as the host addresses it: one per
	// user on the machine, whichever fleets it runs.
	EngineLabel() string
	// Label is project's own watch unit from before the Engine, as the host
	// addresses it: read only to find one and remove it.
	Label(project string) string
	// Install writes u's unit where the host reads it at login and has the
	// host take it: it runs now and at every login. A unit the host holds
	// unchanged is left; a changed one replaces it.
	Install(ctx context.Context, u ServiceUnit) error
	// Remove has the host drop label's unit, which ends its process with a
	// terminate, and removes its file. A label the host holds from a file
	// that is not UnitFile's is dropped, and that file left.
	Remove(ctx context.Context, label string) error
	// Restart ends label's process and runs it again.
	Restart(ctx context.Context, label string) error
	// Start runs label when nothing runs, ending nothing.
	Start(ctx context.Context, label string) error
	// State is label's unit as the host reads it; not Installed when the
	// host holds none.
	State(ctx context.Context, label string) (ServiceJob, error)

	// Unit is u's unit file, as the host reads it.
	Unit(u ServiceUnit) []byte
	// UnitFile is where label's unit is written, read at login.
	UnitFile(label string) (string, error)
	// Units are the labels of every unit file in the host's own unit
	// folder, none when the folder is not there.
	Units() ([]string, error)
	// UnitHolds is whether the unit at path is body, byte for byte.
	UnitHolds(path string, body []byte) bool
	// UnitProgram is the program the unit at path runs.
	UnitProgram(path string) (string, error)
	// UnitPath is the PATH a unit runs with: skein's folder, the folders
	// where path finds each of programs, path's own, then the host's default.
	UnitPath(skein, path string, programs ...string) string
}

// Phase is whether a unit's program runs, in the words doctor gives on
// every system.
type Phase string

// The phases a ServiceJob has. PhaseUnknown is a host that did not say.
const (
	PhaseUnknown Phase = "unknown"
	PhaseRunning Phase = "running"
	PhaseStopped Phase = "stopped"
	PhaseFailed  Phase = "failed"
)

// A ServiceJob is a unit as the host reads it. Decide on Installed, Phase
// and PID; Reason is for showing only.
type ServiceJob struct {
	Installed bool
	Phase     Phase
	PID       int    // 0 when it is not running now
	Path      string // the unit file the host took, as it gives it
	Reason    string // why its last run ended, "" when the host says none
}

// A ServiceUnit is what a unit says: the Engine, at login and again if it
// dies, a project's watch from before it, or, with Socket, the view the host
// starts when its socket is first asked (A-46, #3559).
type ServiceUnit struct {
	Label string
	Skein string // the binary, by its full path
	Dir   string // the fleet repo's folder
	File  string // skein.toml, by its full path
	Log   string // the unit's stdout and stderr: a crash trace on fd 2
	// WatchLog is the watch's own log, handed to it as --log, which it
	// writes and rotates itself (#3527); "" leaves its lines on Log.
	WatchLog string
	Env      map[string]string
	// Args are what Skein runs with: nil is the watch's, and empty, not
	// nil, runs it with none, as skein-engine runs.
	Args []string
	// Socket is a loopback host:port the host listens on and hands the
	// process when it is first asked; set, the unit runs only then, never
	// at login, and is not run again when it exits.
	Socket string
	// Restart is the machine owner's say on the start again after the
	// process dies; the zero value starts it again, after the host's pause.
	Restart ServiceRestart
}

// ServiceRestart is whether a unit that died is left stopped, and the one
// pause before it is started again, 0 for the adapter's own.
type ServiceRestart struct {
	Off   bool
	Pause time.Duration
}
