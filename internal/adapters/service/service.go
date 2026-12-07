// Package service is the Service (spec.Service): the Engine as a login
// service through go-proc/service, this package being its one importer in
// skein, which runs the system's tool through Exec and writes the unit skein
// renders: the plist launchd loads on macOS, the systemd user unit on Linux.
// up --apply --watch installs the Engine's one unit, down removes it with
// the last fleet, doctor reads its state, and each removes a project's own
// watch unit from before the Engine. Under go test only the fakes that
// SKEIN_LAUNCHCTL and SKEIN_SYSTEMCTL name run.
package service

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/go-proc/proc"
	gp "github.com/birdtable/go-proc/service"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// Host is the person's own service manager through Run: launchd's gui
// domain on macOS, systemd's user manager on Linux. GOOS is the system its
// units are written for, this one's where New made it.
type Host struct {
	Run  gp.Runner
	GOOS string
}

var _ spec.Service = Host{}

// New is the person's service manager, through the machine's tool.
func New() Host { return Host{Run: Exec, GOOS: runtime.GOOS} } //nolint:forbidigo // go-proc/service drives the system it runs on, and the unit's format follows it

// linux is whether h writes systemd user units.
func (h Host) linux() bool { return h.GOOS == "linux" }

// EngineLabel is the Engine's one unit as the system names it, one per
// user: dev.skein.engine to launchd, skein-engine.service to systemd.
func (h Host) EngineLabel() string {
	if h.linux() {
		return spec.EngineSystemdUnit
	}
	return spec.EngineLaunchAgent
}

// Label is project's own watch unit from before the Engine, as the system
// names it: dev.skein.<project> to launchd, skein-watch-<project>.service
// to systemd (go-proc/service takes no '@', so it is no template's
// instance). It is read only to find one and remove it.
func (h Host) Label(project string) string {
	if h.linux() {
		return "skein-watch-" + project + ".service"
	}
	return "dev.skein." + project
}

// UnitFile is label's unit in the first folder the system reads at login,
// ~/Library/LaunchAgents or ~/.config/systemd/user: go-proc/service writes
// nowhere else.
func (h Host) UnitFile(label string) (string, error) {
	dirs, err := gp.Folders()
	if err != nil {
		return "", err
	}
	if len(dirs) == 0 {
		return "", gp.ErrAbsent
	}
	if h.linux() {
		return filepath.Join(dirs[0], label), nil
	}
	return filepath.Join(dirs[0], label+".plist"), nil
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
	var out []string
	for _, e := range entries {
		name := e.Name()
		if !h.linux() {
			var ok bool
			if name, ok = strings.CutSuffix(name, ".plist"); !ok {
				continue
			}
		}
		out = append(out, name)
	}
	return out, nil
}

// Unit is u's unit file as the system reads it.
func (h Host) Unit(u spec.ServiceUnit) []byte {
	if h.linux() {
		return systemdUnit(u)
	}
	return plist(u)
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
// a changed unit replaces the one it holds.
func (h Host) Install(ctx context.Context, u spec.ServiceUnit) error {
	if err := h.ours(u.Label); err != nil {
		return err
	}
	p, err := h.plan(u.Label, h.Unit(u))
	if err != nil {
		return err
	}
	for _, l := range []string{u.Log, u.WatchLog} { // the system appends to the log but makes no folder: without one the unit dies at its first start
		if l == "" {
			continue
		}
		if err := os.MkdirAll(filepath.Dir(l), 0o700); err != nil {
			return fmt.Errorf("the unit's log folder: %w", err)
		}
	}
	return gp.Install(ctx, p, h.Run)
}

// Remove has the system drop label, ending its process, and removes its
// unit file.
func (h Host) Remove(ctx context.Context, label string) error {
	if err := h.ours(label); err != nil {
		return err
	}
	p, err := h.plan(label, nil)
	if err != nil {
		return err
	}
	return gp.Remove(ctx, p, h.Run)
}

// Restart ends label's process and runs it again. On macOS go-proc/service
// kickstarts it with -k and, when launchd's code signing refused that
// spawn, once more without.
func (h Host) Restart(ctx context.Context, label string) error {
	p, err := h.plan(label, nil)
	if err != nil {
		return err
	}
	return gp.Restart(ctx, p, h.Run)
}

// Start runs label when nothing runs.
func (h Host) Start(ctx context.Context, label string) error {
	p, err := h.plan(label, nil)
	if err != nil {
		return err
	}
	return gp.Start(ctx, p, h.Run)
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
	if err != nil || !d.Installed {
		return spec.ServiceJob{}, err
	}
	return spec.ServiceJob{Installed: true, Phase: phase(d.Phase), PID: d.PID, Path: d.Path, Reason: d.Reason}, nil
}

// What follows is the service tool's own runner (R8): the one place this
// adapter runs a program, handed to go-proc/service, which builds every
// argv, with the limits the launchers keep for theirs, as an adapter stands
// alone and shares no code with the launchers. Under go test only the
// fakes run.

const launchctlProgram, systemctlProgram = "launchctl", "systemctl"

// fakeVar is the variable that names program's fake, and false for a
// program the runner does not run: under go test only the fake runs, as
// tmux's does.
func fakeVar(program string) (string, bool) {
	switch program {
	case launchctlProgram:
		return "SKEIN_LAUNCHCTL", true
	case systemctlProgram:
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
