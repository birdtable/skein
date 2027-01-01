package spec

import (
	"context"
	"errors"
	"time"
)

// ErrServiceSwitchedOff is Install's and Enable's refusal of a unit the
// system holds switched off, as launchd does a label after launchctl
// disable. Its message holds the command that switches the unit back on,
// which only a person runs.
var ErrServiceSwitchedOff = errors.New("the system holds the unit switched off")

// State's two failures that say something of the login service itself.
// ErrNoLoginService is a plain no: none runs for this account, so no unit
// does. ErrLoginServiceUnread is one that may run and could not be asked: it
// is never taken for a no, as it may have the Engine already.
var (
	ErrNoLoginService     = errors.New("no login service runs for this account")
	ErrLoginServiceUnread = errors.New("whether a login service runs for this account could not be read")
)

// A Service is the host that brings the Engine back after a reboot and
// keeps it running: launchd's user domain on macOS, systemd's user manager
// on Linux, through go-proc/service. cmd/skein wires one in; the
// commands reach it only through this. Its verbs are what they mean on
// every system, never one tool's words. It runs what its unit says, and the
// unit half is its own file format: the plist launchd reads, or a systemd
// unit.
type Service interface {
	// Manager is the login service manager the host drives here, none
	// where it drives none.
	Manager() ServiceManager
	// Ways is what a command needs to know of how the manager works, so
	// none asks which one it is.
	Ways() ServiceWays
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
	// Move has u's unit, installed and enabled, start its program from
	// another path, as u now says. One that runs runs again from there, a
	// stopped one stays stopped, and moved is false for one not installed,
	// not enabled, or there already. One the host does not take is put back
	// as it was. A move cut short is finished by the same call.
	Move(ctx context.Context, u ServiceUnit) (moved bool, err error)
	// Remove has the host drop label's unit, which ends its process with a
	// terminate, and removes its file. A label the host holds from a file
	// that is not UnitFile's is dropped, and that file left.
	Remove(ctx context.Context, label string) error
	// Enable has u's unit start at login, writing its files where the host
	// reads them; it starts and stops nothing.
	Enable(ctx context.Context, u ServiceUnit) error
	// Disable has label's unit not start at login; what runs goes on. On
	// macOS its file is removed. A label with no unit is no error.
	Disable(ctx context.Context, label string) error
	// Restart ends label's process and runs it again, without waiting out
	// the unit's pause.
	Restart(ctx context.Context, label string) error
	// Start runs label when nothing runs, ending nothing, and does not wait
	// out the unit's pause either.
	Start(ctx context.Context, label string) error
	// State is label's unit as the host reads it; not Installed when the
	// host holds none. A host that does not run is ErrNoLoginService, and one
	// that could not be asked ErrLoginServiceUnread.
	State(ctx context.Context, label string) (ServiceJob, error)

	// Unit is u's unit file, as the host reads it; nil for a unit the host
	// refuses, which Install then names.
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

// ServiceManager is a system's login service manager: a value and no name,
// since what a person reads of one is its ServiceWays.
type ServiceManager int

// The managers a Service drives. ManagerNone is a system with none it
// drives, where the Engine runs in a terminal.
const (
	ManagerNone ServiceManager = iota
	ManagerLaunchd
	ManagerSystemd
)

// ServiceWays is how a login service manager works where managers differ,
// each by what it means to a command, and its words for a person.
type ServiceWays struct {
	// UnitWord is a unit file in the manager's own word.
	UnitWord string
	// AtLogin is what a user's unit does at login and at boot, and the step
	// that is a person's, never skein's (R6), for the user named.
	AtLogin func(user string) string
	// NoSession is why the manager may not answer and what a person does,
	// ended by the line that runs the Engine in a terminal; "" where a
	// login always has the manager.
	NoSession string
	// TellsNoName is a manager that does not name a unit to its process, so
	// the unit's environment has to.
	TellsNoName bool
	// ForgetsOff is a manager that keeps no word of a unit switched off at
	// login, so skein keeps its own.
	ForgetsOff bool
	// Probed is a manager whose own faults on this machine doctor looks for.
	Probed bool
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
	// Enabled is whether it starts at login. A macOS unit enabled and not
	// yet loaded is Enabled and not Installed.
	Enabled bool
	Phase   Phase
	PID     int    // 0 when it is not running now
	Path    string // the unit file the host took, as it gives it
	Reason  string // why its last run ended, "" when the host says none
}

// A ServiceUnit is what a unit says: the Engine, at login and again if it
// dies.
type ServiceUnit struct {
	Label string
	Title string // what the system shows a person for it, where it has a place for one
	Skein string // the binary, by its full path
	Dir   string // the folder it runs in
	Log   string // the unit's stdout and stderr: a crash trace on fd 2
	Env   map[string]string
	// Args are what Skein runs with: none, as skein-engine runs.
	Args []string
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

// ServicePause is the pause before a unit is started again where the
// machine sets none: one that cannot start retries once a minute.
const ServicePause = time.Minute

// StartWait is how long a command waits for the Engine once it has the
// login service start it: its own start, and the unit's pause for one that
// fails as it starts, which the service runs again after it. The pause is never taken for
// less than ServicePause, since the unit the service holds may be from
// before the machine set a shorter one.
func (r ServiceRestart) StartWait() time.Duration {
	return max(r.Pause, ServicePause) + EngineStartWait
}
