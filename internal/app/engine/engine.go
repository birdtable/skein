// Package engine is the Engine's application half, below the commands: its
// one login unit, what the host and the Engine's list hold for a project,
// a project's own watch unit from before the Engine, and doctor's word on
// them. Its ports, the host's service and the list, are handed in, never
// imported, and it touches no file itself.
package engine

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strconv"

	"github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/programs"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// Program is the Engine's program, which a release carries beside skein.
const Program = spec.EngineProgram

// Beside is the Engine's program in the release of skein, the running
// skein's full path: the only place the Engine's unit looks, never PATH.
func Beside(skein string) string {
	return programs.Beside(skein, programs.Engine())
}

// DatabaseBeside is skein-database in the release of engine, the Engine's
// program.
func DatabaseBeside(engine string) string {
	return programs.Beside(engine, programs.Database())
}

// DatabaseArgs are the arguments skein-database is started with, by the Engine
// or by a person's command: what c, the machine file, sets of the databases'
// shares, and how many of its day logs it keeps. A share left unset is left
// out, and fits its database's file as that opens. It reads no file of
// settings itself, so a change to these holds from its next start.
func DatabaseArgs(c roster.Machine) []string {
	fleet, machine := c.SetShares()
	var args []string
	for _, f := range []struct {
		flag string
		n    int64
	}{
		{"-fleet-threads", int64(fleet.Threads)},
		{"-fleet-memory", fleet.Memory},
		{"-machine-threads", int64(machine.Threads)},
		{"-machine-memory", machine.Memory},
		{"-log-keep", int64(c.Engine.LogKeepOr())},
	} {
		if f.n > 0 {
			args = append(args, f.flag, strconv.FormatInt(f.n, 10))
		}
	}
	return args
}

// ErrNoProgram is the Engine's program missing beside skein.
var ErrNoProgram = errors.New("the Engine's program is not beside skein")

// ProgramAt is program, the Engine's program beside skein, when runnable
// says it runs, and ErrNoProgram naming where it looked when it does not;
// with no runnable, whether it is there is unread, and said so.
func ProgramAt(program string, runnable func(string) bool) (string, error) {
	switch {
	case runnable == nil:
		return program, fmt.Errorf("whether %s is at %s could not be read", Program, program)
	case !runnable(program):
		return program, fmt.Errorf("%w: %s is not at %s, beside this skein, where the Engine's unit runs it from; a release carries both, and go install gives skein alone",
			ErrNoProgram, Program, program)
	}
	return program, nil
}

// Moving is whether setup writes the Engine's unit again: svc has it
// installed, and its file at path is not unit. unread is what telling the
// unit failed on: with ErrNoProgram an installed unit is left as it is,
// said in the error, and with no unit installed nothing is moved. Where no
// login service runs the error is spec.ErrNoLoginService: no unit runs there.
func Moving(ctx context.Context, svc spec.Service, path string, unit spec.ServiceUnit, unread error) (bool, error) {
	label := svc.EngineLabel()
	job, err := svc.State(ctx, label)
	switch {
	case errors.Is(err, spec.ErrNoLoginService):
		return false, err
	case err != nil:
		return false, fmt.Errorf("whether %s is loaded could not be read: %w", label, err)
	case !job.Installed:
		return false, nil
	case errors.Is(unread, ErrNoProgram):
		return false, fmt.Errorf("%s is left as it is, running what it ran", label)
	case unread != nil:
		return false, fmt.Errorf("where the Engine's unit goes could not be told: %w", unread)
	}
	return !svc.UnitHolds(path, svc.Unit(unit)), nil
}

// GitFolder is the first absolute folder of path, a PATH, that holds a git
// runnable says it runs, and "" where none does or there is no runnable.
func GitFolder(path string, runnable func(string) bool) string {
	for _, d := range filepath.SplitList(path) {
		if filepath.IsAbs(d) && runnable != nil && runnable(filepath.Join(d, "git")) {
			return d
		}
	}
	return ""
}

// Programs is what the Engine's unit is made from: the path of skein, the
// path of the Engine's program, and git's folder.
type Programs struct{ Skein, Engine, GitFolder string }

// Unit is the Engine's unit, and the file svc holds it in: at.Engine, the
// Engine's program by the full path it is typed by, with no argument, in the Engine's
// folder of skein's state folder state, its streams to the panic file there
// (the Engine sends its own to its day log as it starts), with env and a PATH
// that starts at the folder skein is typed from and keeps at.GitFolder, and the
// variable by which the Engine knows its unit started it, started again as
// restart says.
//
// The typed path is the one every release has: in a Mac's app it is the link
// beside the app, so an update changes no unit that is loaded, and a unit
// written by this release starts the older Engine a person goes back to.
//
// TODO(birdtable/go-proc v0.61.0): service.Move takes a loaded unit to the
// path inside the app, by which the system shows the app's name.
func Unit(svc spec.Service, state string, at Programs, env map[string]string, restart spec.ServiceRestart) (string, spec.ServiceUnit, error) {
	label := svc.EngineLabel()
	path, err := svc.UnitFile(label)
	if err != nil {
		return "", spec.ServiceUnit{}, err
	}
	if state == "" {
		return "", spec.ServiceUnit{}, errors.New("skein's state folder is not known, where the Engine logs")
	}
	dir := filepath.Join(state, names.Engine)
	env["PATH"] = svc.UnitPath(programs.Typed(at.Skein, programs.Skein()), at.GitFolder)
	env[spec.EngineServiceEnv] = "1"
	env[spec.EngineDayLogEnv] = "1"
	return path, spec.ServiceUnit{Label: label, Title: programs.Engine().Title, Skein: programs.Typed(at.Engine, programs.Engine()), Dir: dir, Log: filepath.Join(dir, spec.EnginePanicFile), Env: env,
		Args: []string{}, Restart: restart}, nil
}

// When is when the host runs unit, as a line says it.
func When(unit spec.ServiceUnit) string {
	if unit.Restart.Off {
		return "at login, and not again if it dies: engine.restart is off"
	}
	return "at login, and again if it dies"
}

// Found is what the Engine's list holds for one project.
type Found struct {
	// Handed is whether the project is on the list.
	Handed bool
}

// Find is what list holds for project: nothing where there is no list.
func Find(ctx context.Context, list spec.FleetList, project string) (Found, error) {
	var f Found
	if list == nil {
		return f, nil
	}
	listed, err := list.Read(ctx)
	if err != nil {
		return f, err
	}
	f.Handed = slices.ContainsFunc(listed, func(g spec.Fleet) bool { return g.Name == project })
	return f, nil
}

// Stale is why the Engine's loaded unit should run again, "" when it need
// not: it does not run. One whose program is replaced, as by an upgrade,
// ends by itself and its unit starts the new one, and so does a worker
// whose skein is (the commands' stale watch), so neither is stale here.
func Stale(job spec.ServiceJob) string {
	if job.PID == 0 {
		return "loaded, and its program does not run"
	}
	return ""
}
