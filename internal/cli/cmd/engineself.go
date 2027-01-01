package cmd

// A person's command that hands its round to the Engine starts the Engine
// where it does not answer: through its unit where one is installed, else
// skein-engine beside this skein, started as a terminal would start it. One
// that can't be brought up in its wait refuses, saying what
// failed and how to start it by hand: the command no longer runs its own
// round while the Engine is down. An agent's command and the Engine's
// worker hand nothing (commandDoor), so neither starts or waits on it.

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/birdtable/skein/internal/app/engine"
	"github.com/birdtable/skein/internal/app/enginecmd"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/reasons"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/surfaces/cli/ui"
)

// RunEngine starts the Engine's program detached, its output added to log,
// and is its run; cmd/skein wires it. Unwired, no Engine is started
// where no service runs it.
var RunEngine func(program, log string, env []string) (spec.EngineStarted, error) //nolint:gochecknoglobals // wired by cmd/skein

// BringUp starts the Engine, which does not answer on door, and waits for
// it: spec.EngineStartWait for a program it runs itself, and awaitUnit's
// time for a unit's. Its error wraps spec.ErrEngineDown and says what failed
// and how to start it by hand, or that its unit may still start it.
func BringUp(ctx context.Context, d paths.Dirs, door spec.EngineDoor) error {
	began := time.Now()
	if err := bringUp(ctx, d, door, aloud{}); err != nil {
		return err
	}
	con.Info("%s", con.Note(startedLine("", time.Since(began))))
	return nil
}

// A teller says a start's steps: what it changes, what it notes, and what a
// wait that goes on is for.
type teller interface {
	change(format string, a ...any)
	note(line string)
	waits(line string)
}

// aloud says each step as a command that acts does, and quietly says none
// but a wait, beside the answer, for a read that says its one line itself.
type (
	aloud   struct{}
	quietly struct{}
)

func (aloud) change(format string, a ...any) { con.Change(format, a...) }
func (aloud) note(line string)               { con.Info("%s", con.Note(line)) }
func (aloud) waits(line string)              { con.Info("%s", con.Note(line)) }
func (quietly) change(string, ...any)        {}
func (quietly) note(string)                  {}
func (quietly) waits(line string) {
	if !ui.Run.Quiet {
		ui.Aside(line)
	}
}

// seconds is took to a tenth of a second.
func seconds(took time.Duration) string { return fmt.Sprintf("%.1f s", took.Seconds()) }

// bringUp is BringUp, its steps said through tell.
func bringUp(ctx context.Context, d paths.Dirs, door spec.EngineDoor, tell teller) error {
	label, ran, err := startIt(ctx, d, tell)
	switch {
	case err != nil:
	case label != "":
		err = awaitUnit(ctx, d, door, label, tell)
	default:
		err = engine.AwaitRun(ctx, door, ran, d.State, time.Now().Add(spec.EngineStartWait))
	}
	if errors.Is(err, spec.ErrEngineRestarting) {
		return err // nothing needs starting: its unit is still on it
	}
	if err != nil {
		return fmt.Errorf("%w, and could not be started: %w. %s", spec.ErrEngineDown, err, reasons.StartIt())
	}
	return nil
}

// loadedUnit is the label of the Engine's unit where launchd has it
// installed, the one a start goes through (startIt), and "" otherwise or
// where it could not be read.
func loadedUnit(ctx context.Context) string {
	l := launchd()
	if !loginServiceHere || l == nil {
		return ""
	}
	if job, err := l.State(ctx, l.EngineLabel()); err == nil && job.Installed {
		return l.EngineLabel()
	}
	return ""
}

// startIt starts the Engine through its installed unit, or, with none, the
// program beside this skein, each said as a change through tell. It is
// the unit's label where its service has the run, else the program's own run.
func startIt(ctx context.Context, d paths.Dirs, tell teller) (label string, _ spec.EngineStarted, _ error) {
	// A unit engine enable wrote on macOS is loaded at the next login, so
	// until then a start is by hand though start at login is on.
	unit, login := "has no login service to start it", "start at login is off: "+enableLine()+" turns it on"
	if l := launchd(); loginServiceHere && l != nil {
		label = l.EngineLabel()
		job, none, err := unitJob(ctx, l)
		if err != nil {
			return "", spec.EngineStarted{}, fmt.Errorf("whether %s is loaded could not be read: %w%s", label, err, noSession(err))
		}
		if none != "" {
			login = "start at login is off: " + none
		}
		if job.Installed {
			tell.change("start %s  the Engine, which does not answer on its socket", label)
			if job.Phase == spec.PhaseRunning {
				return label, spec.EngineStarted{}, nil
			}
			return label, spec.EngineStarted{}, l.Start(ctx, label)
		}
		if job.Enabled {
			unit, login = "is started by "+label+" only from the next login", "start at login is on, from the next login"
		}
	}
	program, err := engineProgram()
	if err != nil {
		return "", spec.EngineStarted{}, err
	}
	tell.change("start %s  the Engine, which does not answer and %s", program, unit)
	if RunEngine == nil || d.State == "" {
		return "", spec.EngineStarted{}, errors.New("this skein can't start a program, or has no state folder")
	}
	log := filepath.Join(d.State, names.Engine, spec.EngineLogFile)
	ran, err := RunEngine(program, filepath.Join(d.State, names.Engine, spec.EnginePanicFile), append(os.Environ(), spec.EngineDayLogEnv+"=1")) //nolint:forbidigo // the Engine runs with the person's environment, as from their terminal
	if err == nil {
		tell.note(fmt.Sprintf("started %s as process %d, and %s; %s stops it; it logs to %s", engine.Program, ran.PID, login, names.Expand(names.Tool+" engine stop"), log))
	}
	return "", ran, err
}

// enableLine is the line that has the Engine start at login.
func enableLine() string { return names.Tool + " " + names.EngineEnable }

// handUp is hand, where the Engine is down started first (bringUp) and c
// handed again; one that can't be started is NoWorker with bringUp's
// error, which engineDown refuses.
func handUp(ctx context.Context, fl *crew, door spec.EngineDoor, c spec.EngineCommand, actions int) (spec.EngineApplied, enginecmd.Handed, error) {
	done, handed, err := hand(ctx, door, fl, c, actions)
	if handed != enginecmd.NoWorker {
		return done, handed, err
	}
	if err := BringUp(ctx, fl.Dirs, door); err != nil {
		return done, handed, err
	}
	return hand(ctx, door, fl, c, actions)
}

// engineDown is a person's command refused, not ready, where the Engine is
// down and could not be started: err says what failed and how to start it.
func engineDown(err error) int {
	return ending.As(ending.NotReady, ui.End(ui.Refused(err.Error()).Because(engineCause(err))))
}

// looseEngine is doctor's line while the Engine answers and no unit is
// installed to start it at login, as a command's start leaves it.
func looseEngine(ctx context.Context, d paths.Dirs) []string {
	if EngineDoor == nil || d.State == "" || EngineDoor(d.State).Up(ctx) != nil || keptAtLogin(ctx) {
		return nil
	}
	return []string{spec.EngineTitle + " runs, started by a command, and start at login is off: " + enableLine() + " turns it on"}
}

// stoppedEngine is doctor's finding while the Engine is down: what doctor
// could not read for it, and the line that starts it.
func stoppedEngine(ctx context.Context, d paths.Dirs) []string {
	if EngineDoor == nil || d.State == "" || !errors.Is(EngineDoor(d.State).Up(ctx), spec.ErrEngineDown) {
		return nil
	}
	return []string{"the Engine is not running, so its records, the databases' sizes and the fleets it looks after are not read. " + reasons.StartIt()}
}

// unitInstalled is whether the Engine's unit is installed; one that can't
// be read counts as installed, so nothing is said or stopped for it.
func unitInstalled(ctx context.Context) bool {
	l := launchd()
	if !loginServiceHere || l == nil {
		return false
	}
	job, _, err := unitJob(ctx, l)
	return err != nil || job.Installed
}

// keptAtLogin is whether the Engine starts at login; one that can't be read
// counts as kept, so nothing is said for it.
func keptAtLogin(ctx context.Context) bool {
	on, err := startsAtLogin(ctx)
	return on || err != nil
}

// stopLoose stops an Engine that answers while its unit is not installed,
// as a command's start leaves it, before the unit is loaded: the unit's
// Engine would find the engine's lock held, fail, and be started again and
// again. One Engine runs, under the unit; its fleets are its list's, which
// the unit's Engine owns again.
func stopLoose(ctx context.Context, d paths.Dirs, installed bool) int {
	if installed || EngineDoor == nil || d.State == "" {
		return 0
	}
	door, owned, _, err := runningEngine(ctx, d.State)
	if err != nil {
		return 0 // none answers, so none holds the lock
	}
	con.Change("stop the Engine  it runs with no %s, and the one loaded now is the one Engine", unitWord())
	code, err := stopEngine(ctx, door, owned.Fleets, d.State)
	if err != nil {
		return ending.As(ending.Failed, ui.Die("%v", err))
	}
	return code
}
