// Package journey plays a scripted day over the made-up machine, through
// the real binary: a list of steps (run a command, advance the clock, change
// a file, send a hook event), each with what it must leave behind (its
// stdout, its exit code and the ledger lines it wrote). A failing step
// names its number and its command.
//
// It is the scaffolding the journeys share: clitest's binary,
// built once, with the fake tmux as the launcher and the fake claude as the
// runtime, so no real session, claude, tmux or superset ever runs.
//
// The clock is a time the journey holds. The binary reads
// the machine's own time, and no variable of its environment moves it, so
// the journey moves its inputs instead: an event or a file a step writes is
// written at now, and each Advance makes every one written before it older
// by as much, so a command after it reads each at its age in the day, as
// acceptance's cases stamp theirs back from time.Now(). What the binary
// wrote itself keeps the time it was written at. An event is a row in the
// journey's skein-engine too, where the binary reads it, and a row is never
// changed: an Advance starts the Engine again on fleets' databases emptied,
// and puts each event in again at its age.
package journey

import (
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/facts/event"
	"github.com/birdtable/skein/internal/tooling/acceptance/enginetest"
	"github.com/birdtable/skein/internal/tooling/clitest"
	"github.com/birdtable/skein/internal/tooling/standin"
)

// A Journey is one confined machine and the day played on it.
type Journey struct {
	t *testing.T
	// Dir is the project's folder, where every command runs.
	Dir string
	// Env is the binary's environment over the confinement: its own config,
	// state and data folders, one signed-in config home and the fake tmux.
	// A step may set a key in it (SKEIN_AGENT, as an agent runs a command).
	Env map[string]string
	// Clock is the day's time, from the binary's now when Play starts. The
	// binary takes no time from the journey: it reads the machine's own, so
	// the day moves by aging what the journey wrote (age), and Clock keeps
	// the count of how far.
	Clock time.Time

	now func() time.Time // the binary's time, the machine's unless a test pins it

	owner *testing.T // the journey's own test, which its Engine lives as long as
	stop  func()     // stops the journey's Engine

	events []event.Event // the events the day sent, aged by each Advance
	files  []string      // the files the day wrote, aged by each Advance
}

// New is a journey on a machine of its own: the case's own folders, so
// two journeys side by side share nothing.
func New(t *testing.T) *Journey {
	t.Helper()
	tmux := standin.Place(t, t.TempDir(), "tmux")
	fakes := t.TempDir()
	j := &Journey{t: t, Dir: t.TempDir(), Env: map[string]string{
		"XDG_CONFIG_HOME": t.TempDir(), "XDG_DATA_HOME": t.TempDir(),
		"CLAUDE_CONFIG_DIR": clitest.SignedIn(t, t.TempDir()),
		"SKEIN_TMUX":        tmux, "SKEIN_FAKE_TMUX_DIR": t.TempDir(),
		// one for every part: an Engine's worker on call takes no Command run
		// with another environment
		"HOME": t.TempDir(), "SKEIN_CLAUDE": standin.Place(t, fakes, "claude"), "SKEIN_SUPERSET": standin.Place(t, fakes, "superset"),
		"SKEIN_CSWAP_DIR": filepath.Join(fakes, "no-switcher"),
	}, now: time.Now, owner: t}
	j.stop = enginetest.Start(t, j.Dir, j.Env)
	return j
}

// State is skein's state folder on the journey's machine.
func (j *Journey) State() string { return filepath.Join(j.Env["XDG_STATE_HOME"], "skein") }

// Data is skein's data folder on the journey's machine.
func (j *Journey) Data() string { return filepath.Join(j.Env["XDG_DATA_HOME"], "skein") }

// T is the journey's test, for a Do step that needs one.
func (j *Journey) T() *testing.T { return j.t }

// Ledger is what the Engine keeps of the journey's project, a JSON line each.
func (j *Journey) Ledger() string { return enginetest.Ledger(j.t, j.Env, Project) }

// Project is the project a journey's steps make, whose ledger they are held to.
const Project = "tidy"

// Play runs the steps in order, on a clock that starts at the binary's now. The first step that fails ends the journey,
// naming its number and its command.
func (j *Journey) Play(steps ...Step) {
	j.t.Helper()
	if err := j.play(steps); err != nil {
		j.t.Fatal(err)
	}
}

// Part plays the steps as a subtest named id, so each stretch of a journey
// passes or fails by its own name. Once a part has failed, the ones after
// it are skipped by name, never passed on a machine left half made. A
// folder a step takes from T() goes when its part ends.
func (j *Journey) Part(id string, steps ...Step) {
	j.t.Helper()
	whole := j.t
	broken := whole.Failed()
	whole.Run(id, func(t *testing.T) {
		if broken {
			t.Skip("not run: an earlier part of the journey failed")
		}
		j.t = t
		defer func() { j.t = whole }()
		j.Play(steps...)
	})
}

// play is Play's day, its first failing step returned as the error.
func (j *Journey) play(steps []Step) error {
	j.t.Helper()
	if j.Clock.IsZero() { // a journey in parts keeps one day
		j.Clock = j.now()
	}
	for i, s := range steps {
		if err := j.step(s); err != nil {
			return fmt.Errorf("step %d (%s): %w", i+1, s.name, err)
		}
	}
	return nil
}
