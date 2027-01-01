// Package service is the Service (spec.Service): the Engine as a login
// service through go-proc/service, this package being its one importer in
// skein, which runs the system's tool through Exec and writes the unit skein
// renders: the plist launchd loads on macOS, the systemd user unit on Linux.
// engine enable installs the Engine's one unit, engine disable removes it,
// doctor reads its state, and a fleet start removes the fleet's own watch
// unit from before the Engine. Under go test only the fakes that
// SKEIN_LAUNCHCTL and SKEIN_SYSTEMCTL name run.
package service

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/go-proc/proc"
	gp "github.com/birdtable/go-proc/service"

	"github.com/birdtable/skein/internal/kernel/runcost"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// Host is the person's own service manager through Run: launchd's gui
// domain on macOS, systemd's user manager on Linux. Kind is the one
// go-proc/service renders units for here, as New reads it.
type Host struct {
	Run  gp.Runner
	Kind spec.ServiceManager
	// Pause waits d between a bootstrap's tries; nil waits on the clock.
	Pause func(ctx context.Context, d time.Duration) error
	// Check is whether the manager runs here; nil is go-proc's own.
	Check func(ctx context.Context, s gp.Scope, run gp.Runner) error
}

var _ spec.Service = Host{}

// New is the person's service manager, through the machine's tool.
func New() Host { return Host{Run: Exec, Kind: manager()} }

// manager is the login service manager go-proc/service drives here, as its
// HostManager names it. Task Scheduler, which skein renders no unit for, and
// a system with none are none.
func manager() spec.ServiceManager {
	switch gp.HostManager() {
	case gp.ManagerSystemd:
		return spec.ManagerSystemd
	case gp.ManagerLaunchd:
		return spec.ManagerLaunchd
	case gp.ManagerTaskScheduler, gp.ManagerNone:
	}
	return spec.ManagerNone
}

// Manager is the login service manager h drives.
func (h Host) Manager() spec.ServiceManager { return h.Kind }

// linux is whether h writes systemd user units.
func (h Host) linux() bool { return h.Kind == spec.ManagerSystemd }

// EngineLabel is the Engine's one unit as the system names it, one per
// user: dev.skein.engine to launchd, skein-engine.service to systemd.
func (h Host) EngineLabel() string {
	if h.linux() {
		return labelOf(spec.EngineProgram)
	}
	return spec.EngineLaunchAgent
}

// named is name's unit as go-proc/service makes it for this system: what
// its manager addresses it by and, where the manager reads units from
// files, its file. What it runs is a path every system calls a full one,
// and is no unit's.
func named(name string) (gp.Plan, error) {
	root, err := filepath.Abs(string(filepath.Separator))
	if err != nil {
		return gp.Plan{}, err
	}
	return gp.Description{Name: name, Argv: []string{root}}.Plan()
}

// labelOf is what this system's manager addresses name's unit by, name
// itself where go-proc/service makes none.
func labelOf(name string) string {
	p, err := named(name)
	if err != nil {
		return name
	}
	return p.Name
}

// nameOf is label without what this system's manager adds to a unit's name.
func nameOf(label string) string {
	return strings.TrimSuffix(label, strings.TrimPrefix(labelOf(spec.EngineProgram), spec.EngineProgram))
}

// Label is project's own watch unit from before the Engine, as the system
// names it: dev.skein.<project> to launchd, skein-watch-<project>.service
// to systemd (go-proc/service takes no '@', so it is no template's
// instance). It is read only to find one and remove it.
func (h Host) Label(project string) string {
	if h.linux() {
		return labelOf("skein-watch-" + project)
	}
	return "dev.skein." + project
}

// UnitFile is the file go-proc/service writes label's unit to, in the first
// folder the system reads at login. A label it makes no unit of, or a
// manager that keeps its units in no file, has none.
func (h Host) UnitFile(label string) (string, error) {
	p, err := named(nameOf(label))
	if err != nil {
		return "", err
	}
	if len(p.Files) == 0 || p.Files[0].Path == "" {
		return "", gp.ErrAbsent
	}
	return p.Files[0].Path, nil
}

// Units are the labels of every unit file in the user's unit folder, by
// UnitFile's naming, none when the folder is not there.
func (h Host) Units() ([]string, error) {
	path, err := h.UnitFile(h.EngineLabel())
	if err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(filepath.Dir(path))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	end := strings.TrimPrefix(filepath.Base(path), h.EngineLabel()) // what the system adds to a label for its file
	var out []string
	for _, e := range entries {
		name := e.Name()
		if !h.linux() {
			var ok bool
			if name, ok = strings.CutSuffix(name, end); !ok {
				continue
			}
		}
		out = append(out, name)
	}
	return out, nil
}

// Unit is u's unit file as the system reads it, as go-proc/service renders
// it, nil for one it refuses. On Linux it starts with skein's marker line.
func (h Host) Unit(u spec.ServiceUnit) []byte {
	p, err := h.unitPlan(u)
	if err != nil || len(p.Files) == 0 {
		return nil
	}
	return []byte(p.Files[0].Body)
}

// description is u as go-proc/service's Description: skein with u.Args in
// u.Dir, its output appended to u.Log, at login and again whenever it exits
// non-zero or dies, after u.Restart's pause. The Engine exits 0 only when
// it is stopped on purpose (^C, or the manager's SIGTERM), so a stopped
// Engine stays stopped. With u.Restart.Off a unit that died stays stopped
// until the next login. The Name is the label without what
// go-proc/service adds to it here.
func description(u spec.ServiceUnit) gp.Description {
	d := gp.Description{
		Name:  nameOf(u.Label),
		Title: u.Title,
		Argv:  append([]string{u.Skein}, u.Args...),
		Dir:   u.Dir, Log: u.Log,
		Restart: gp.RestartOnFailure, RestartDelay: spec.ServicePause,
		Priority: gp.PriorityInteractive, // an unset ProcessType gets launchd's light resource limits, which put the Engine below the builds
	}
	keys := slices.Sorted(maps.Keys(u.Env))
	for _, k := range keys {
		d.Env = append(d.Env, k+"="+u.Env[k])
	}
	switch {
	case u.Restart.Off:
		d.Restart, d.RestartDelay = gp.RestartNever, 0
	case u.Restart.Pause > 0:
		d.RestartDelay = u.Restart.Pause.Truncate(time.Second)
	}
	return d
}

// unitPlan is u's plan as go-proc/service renders it here, a systemd unit
// with skein's marker line first.
func (h Host) unitPlan(u spec.ServiceUnit) (gp.Plan, error) {
	p, err := description(u).Plan()
	if err != nil {
		return gp.Plan{}, err
	}
	if h.linux() && len(p.Files) > 0 {
		p.Files[0].Body = unitMarker + "\n" + p.Files[0].Body
	}
	return p, nil
}

// UnitProgram is the program the unit at path runs.
func (h Host) UnitProgram(path string) (string, error) {
	if !h.linux() {
		return plistProgram(path)
	}
	b, err := os.ReadFile(path) //nolint:gosec // the person's own systemd folder
	if err != nil {
		return "", err
	}
	p, err := systemdProgram(b)
	if err != nil {
		return "", fmt.Errorf("%s: %w", path, err)
	}
	return p, nil
}

// ours refuses a file at label's path that skein did not write, by name: on
// Linux skein edits and removes no unit without its marker line. A missing
// file is ours to write.
func (h Host) ours(label string) error {
	if !h.linux() {
		return nil
	}
	path, err := h.UnitFile(label)
	if err != nil {
		return err
	}
	b, err := os.ReadFile(path) //nolint:gosec // the person's own systemd folder
	switch {
	case os.IsNotExist(err):
		return nil
	case err != nil:
		return err
	case !written(b):
		return fmt.Errorf("%s is not skein's: its first line is not skein's marker, so skein leaves it as it is; move it aside to let skein write its own", path)
	}
	return nil
}

// plan is label's plan with body as its file. A nil body is a plist that
// names the label alone: go-proc/service checks a plan by its file before
// it reads, runs or drops the unit, and reads the file on disk for a drop.
func (h Host) plan(label string, body []byte) (gp.Plan, error) {
	path, err := h.UnitFile(label)
	if err != nil {
		return gp.Plan{}, err
	}
	if body == nil && !h.linux() {
		body = []byte(`<?xml version="1.0" encoding="UTF-8"?>
<plist version="1.0"><dict><key>Label</key><string>` + label + `</string></dict></plist>
`)
	}
	return gp.Plan{Name: label, Files: []gp.File{{Path: path, Body: string(body)}}}, nil
}

// Install writes u's unit and has the system take it, enabled and running;
// a changed unit replaces the one it holds. A log the system wrote before,
// readable by others, is made the owner's alone first, as go-proc/service
// takes no other.
func (h Host) Install(ctx context.Context, u spec.ServiceUnit) error {
	return h.withUnit(ctx, u, gp.Install)
}

// Move has u's unit start its program from where u has it, through
// go-proc/service's Move. An interrupt does not cut it: each call of the tool
// has its own limit, and a unit taken down by it is brought up again.
func (h Host) Move(ctx context.Context, u spec.ServiceUnit) (bool, error) {
	if err := h.ours(u.Label); err != nil {
		return false, err
	}
	to, err := h.unitPlan(u)
	if err != nil {
		return false, err
	}
	from, err := gp.Stored(nameOf(u.Label), gp.User)
	if err != nil {
		return false, err
	}
	if err := logFolder(u.Log); err != nil {
		return false, err
	}
	return gp.Move(context.WithoutCancel(ctx), from, to, h.runner(u.Label))
}

// Enable writes u's unit for the next login and starts and stops nothing.
func (h Host) Enable(ctx context.Context, u spec.ServiceUnit) error {
	return h.withUnit(ctx, u, gp.Enable)
}

// Disable has label not start at login, and starts and stops nothing.
func (h Host) Disable(ctx context.Context, label string) error {
	return h.withLabel(ctx, label, gp.Disable)
}

// act is one of go-proc/service's writes over a plan.
type act func(context.Context, gp.Plan, gp.Runner) error

// withUnit does do with u's plan, its log folder made first.
func (h Host) withUnit(ctx context.Context, u spec.ServiceUnit, do act) error {
	if err := h.ours(u.Label); err != nil {
		return err
	}
	p, err := h.unitPlan(u)
	if err != nil {
		return err
	}
	if err := logFolder(u.Log); err != nil {
		return err
	}
	return switchedOff(do(ctx, p, h.runner(u.Label)))
}

// switchedOff is err, matching spec.ErrServiceSwitchedOff too where
// go-proc/service says the unit is on the system's list of switched-off
// ones. Its words stay go-proc's, which name the command to run.
func switchedOff(err error) error {
	if errors.Is(err, gp.ErrOnDisabledList) {
		return offError{err}
	}
	return err
}

// offError is what switchedOff adds spec's name to.
type offError struct{ error }

func (e offError) Unwrap() []error { return []error{e.error, spec.ErrServiceSwitchedOff} }

// withLabel does do with the plan that names label alone.
func (h Host) withLabel(ctx context.Context, label string, do act) error {
	if err := h.ours(label); err != nil {
		return err
	}
	p, err := h.plan(label, nil)
	if err != nil {
		return err
	}
	return do(ctx, p, h.runner(label))
}

// logFolder makes log's folder, which the system does not make, and the log
// a unit before this one left the owner's alone (ownersLog).
func logFolder(log string) error {
	if log == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(log), 0o700); err != nil {
		return fmt.Errorf("the unit's log folder: %w", err)
	}
	return ownersLog(log)
}

// ownersLog makes the regular file at log the owner's alone, as
// go-proc/service makes a new one: an older unit's log, made by the system
// under its umask, is not, and it takes no such log. A missing log is its to
// make; anything else at the path it refuses by name.
func ownersLog(log string) error {
	fi, err := os.Lstat(log)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil
	case err != nil:
		return fmt.Errorf("the unit's log: %w", err)
	case !fi.Mode().IsRegular():
		return nil
	}
	if err := os.Chmod(log, 0o600); err != nil {
		return fmt.Errorf("the unit's log, made the owner's alone: %w", err)
	}
	return nil
}

// Remove has the system drop label, ending its process, and removes its
// unit file.
func (h Host) Remove(ctx context.Context, label string) error {
	return h.withLabel(ctx, label, gp.Remove)
}

// Restart ends label's process and runs it again at once: a stop, then a
// start, whatever is left of the unit's pause.
func (h Host) Restart(ctx context.Context, label string) error {
	return h.runNow(ctx, label, gp.Restart, true)
}

// Start runs label at once when nothing runs, ending nothing.
func (h Host) Start(ctx context.Context, label string) error {
	return h.runNow(ctx, label, gp.Start, false)
}

// phase is go-proc/service's phase in doctor's words.
func phase(p gp.Phase) spec.Phase {
	switch p {
	case gp.PhaseRunning:
		return spec.PhaseRunning
	case gp.PhaseStopped:
		return spec.PhaseStopped
	case gp.PhaseFailed:
		return spec.PhaseFailed
	default:
		return spec.PhaseUnknown
	}
}

// State is label's unit as launchctl print or systemctl show gives it.
func (h Host) State(ctx context.Context, label string) (spec.ServiceJob, error) {
	p, err := h.plan(label, nil)
	if err != nil {
		return spec.ServiceJob{}, err
	}
	d, err := gp.Detail(ctx, p, h.Run)
	if err != nil {
		return spec.ServiceJob{}, h.unread(ctx, err)
	}
	if !d.Installed {
		// A plist launchd has not loaded reads as no unit here, as the plan
		// names its label alone; launchd takes it at the next login.
		if h.linux() {
			return spec.ServiceJob{}, nil
		}
		_, err := os.Stat(p.Files[0].Path)
		if errors.Is(err, fs.ErrNotExist) {
			err = nil
		} else if err == nil {
			return spec.ServiceJob{Enabled: true}, nil
		}
		return spec.ServiceJob{}, err
	}
	return spec.ServiceJob{Enabled: d.Enabled, Installed: true, Phase: phase(d.Phase), PID: d.PID, Path: d.Path, Reason: d.Reason}, nil
}

// unread is why State failed on err: the manager does not run here, or it could
// not be asked either, or, where it runs and answers, err as it is.
func (h Host) unread(ctx context.Context, err error) error {
	check := h.Check
	if check == nil {
		check = gp.Check
	}
	switch no := check(ctx, gp.User, h.Run); {
	case no == nil:
		return err
	case errors.Is(no, gp.ErrNotRunning), errors.Is(no, gp.ErrAbsent):
		return fmt.Errorf("%w: %w", spec.ErrNoLoginService, no)
	default:
		return fmt.Errorf("%w: %w; %w", spec.ErrLoginServiceUnread, no, err)
	}
}

// What follows is the service tool's own runner (R8): the one place this
// adapter runs a program, handed to go-proc/service, which builds every
// argv, with the limits the launchers keep for theirs, as an adapter stands
// alone and shares no code with the launchers. Under go test only the
// fakes run.

// fakeVar is the variable that names program's fake, and false for a
// program the runner does not run: under go test only the fake runs, as
// tmux's does.
func fakeVar(program string) (string, bool) {
	switch program {
	case gp.ManagerLaunchd.Tool():
		return "SKEIN_LAUNCHCTL", true
	case gp.ManagerSystemd.Tool():
		return "SKEIN_SYSTEMCTL", true
	default:
		return "", false
	}
}

// ToolTimeout is the longest one call of the service tool may take.
const ToolTimeout = 30 * time.Second

// The ways Exec refuses.
var (
	ErrNotATool   = errors.New("the service runner runs the service tool only")
	ErrToolInTest = errors.New("a test never runs the machine's service tool: set its SKEIN_ variable to a fake")
)

// toolPath is the program's fake, named by its variable, which must be an
// absolute path, or the program on PATH. Under go test only the fake runs.
func toolPath(program string) (string, error) {
	v, ok := fakeVar(program)
	if !ok {
		return "", fmt.Errorf("%s: %w", program, ErrNotATool)
	}
	if p := os.Getenv(v); p != "" { //nolint:forbidigo // the tool's fake, named by its own SKEIN_ variable, as tmux's is
		if !filepath.IsAbs(p) {
			return "", fmt.Errorf("%s=%q is not an absolute path", v, p)
		}
		return p, nil
	}
	if testing.Testing() {
		return "", fmt.Errorf("%s: %w", v, ErrToolInTest)
	}
	return exec.LookPath(program)
}

// Exec is go-proc/service's Runner: what the tool printed, its exit code,
// and an error only when it could not be run or did not end in time.
func Exec(ctx context.Context, argv []string) ([]byte, int, error) {
	if len(argv) == 0 {
		return nil, 0, ErrNotATool
	}
	path, err := toolPath(argv[0])
	if err != nil {
		return nil, 0, err
	}
	return run(ctx, path, argv, ToolTimeout, maxOutput)
}

// maxOutput is the most read back of one call of the service tool.
const maxOutput = 1 << 20

// run runs path with argv's arguments under limit and maxOut, through
// go-proc's Run: what it printed, and its stderr after that when it exited
// non-zero, as the error's text. The tool's whole tree ends with the run.
func run(ctx context.Context, path string, argv []string, limit time.Duration, maxOut int) ([]byte, int, error) {
	runcost.Started(runcost.Name(path, argv[1:]...))
	defer runcost.Trace(filepath.Base(path) + " " + strings.Join(argv[1:min(len(argv), 2)], " "))()
	r, err := proc.Run(ctx, proc.Cmd{
		Path: path, Args: argv[1:],
		Env:     os.Environ(), //nolint:forbidigo // cli.config.3: the tool is handed this process's environment, as it was through os/exec (XDG_RUNTIME_DIR, the user's bus)
		Timeout: limit, MaxOutput: maxOut,
	})
	var ended proc.Ended
	switch {
	case errors.As(err, &ended) && ended.Why == proc.WhyDeadline:
		return nil, 0, fmt.Errorf("%q: did not answer in %s", argv, limit)
	case errors.As(err, &ended) && ended.Why == proc.WhyCap:
		return nil, 0, fmt.Errorf("%q: printed more than %d bytes", argv, maxOut)
	case err != nil:
		return nil, 0, fmt.Errorf("%q: %w", argv, err)
	case r.Code != 0:
		return append(r.Stdout, r.Stderr...), r.Code, nil
	}
	return r.Stdout, 0, nil
}
