package cmd

import (
	"errors"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// unreadUnit is a stopped unit whose file names no program doctor can read.
type unreadUnit struct{ *fakeEngineUnit }

func (unreadUnit) UnitProgram(string) (string, error) { return "", errors.New("no such file") }

// The commands that stand alone or read the present never start a stopped
// Engine, though a person types them with --apply; and doctor says it is not
// running, what it could not read for it, and the line that starts it.
//
// What it costs when this fails: a look at the machine leaves a program
// running on it, engine stop starts what it is asked to stop, or doctor
// passes a machine whose Engine is down.
func TestACommandThatNeedsNoEngineNeverStartsIt(t *testing.T) { // serial: it swaps EngineDoor, launchd and the Engine's readers
	p := newProject(t, asleepRoster)
	d := paths.Dirs{Home: p.home, State: isolate.TempDir(t), Config: isolate.TempDir(t)}
	swap(t, &launchdHere, true)
	swap(t, &EngineLooks, func(string) spec.EngineLook { return engineLooks{err: spec.ErrEngineDown} })
	swap(t, &EngineTraces, func(string) spec.EngineTraces { return engineLeft{} })
	for _, c := range []struct {
		name, says string
		run        func() int
	}{
		{"version", "skein", func() int { return Version("v0.0.0", "abc", false) }},
		{"doctor", "the Engine is not running, so its records, the databases' sizes and the fleets it keeps are not read. Start it: skein engine start", func() int { return Doctor(DoctorOptions{File: p.file}) }},
		{"engine", "The Engine isn't running", func() int { return EngineLookRun(t.Context(), d, false) }},
		{"engine stop", "the Engine is not running", func() int { return EngineStop(t.Context(), d, EngineStopOptions{}) }},
		{"job", "", func() int { return Job(d, JobOptions{}) }},
	} {
		t.Run(c.name, func(t *testing.T) { // serial: as its test
			unit := &fakeEngineUnit{job: spec.ServiceJob{Installed: true, Phase: spec.PhaseStopped}}
			engineHere(t, &fakeDoor{}, unit)
			swap(t, &launchd, func() spec.Service { return unreadUnit{unit} })
			t.Setenv("SKEIN_AGENT", "")
			dryRun(t, false)
			out, code := capture(t, c.run)
			if unit.starts != 0 || strings.Contains(out, "Engine started") {
				t.Errorf("%d starts, want none:\n%s", unit.starts, out)
			}
			if !strings.Contains(out, c.says) || code == ending.Code(ending.Usage) {
				t.Errorf("exit %d, want %q said:\n%s", code, c.says, out)
			}
		})
	}
}
