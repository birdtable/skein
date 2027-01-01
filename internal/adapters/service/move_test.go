package service

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/birdtable/go-proc/proc"
	gp "github.com/birdtable/go-proc/service"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
	"github.com/birdtable/skein/internal/tooling/standin"
)

// installed is the Engine's unit installed through the stand-in of this
// system's service tool and running, and two programs for it to run, the
// first its own.
func installed(t *testing.T) (h Host, u spec.ServiceUnit, other string) {
	t.Helper()
	manages(t)
	launchd, systemd := standin.Place(t, isolate.TempDir(t), launchctl), standin.Place(t, isolate.TempDir(t), "systemctl")
	isolate.Home(t, isolate.TempDir(t))
	t.Setenv("SKEIN_LAUNCHCTL", launchd)
	t.Setenv("SKEIN_SYSTEMCTL", systemd)
	t.Setenv("SKEIN_FAKE_LAUNCHCTL_DIR", isolate.TempDir(t))
	t.Setenv("SKEIN_FAKE_SYSTEMCTL_DIR", isolate.TempDir(t))
	dir := isolate.TempDir(t)
	var at []string
	for _, name := range []string{"one", "other"} {
		at = append(at, filepath.Join(dir, proc.LocalFileName(name)))
		if err := os.WriteFile(at[len(at)-1], nil, 0o700); err != nil { // a program, which the move asks for
			t.Fatal(err)
		}
	}
	h = New()
	u = unitFor()
	u.Label, u.Skein, u.Log = h.EngineLabel(), at[0], filepath.Join(dir, "log", "engine.log")
	if err := h.Install(t.Context(), u); err != nil {
		t.Fatal(err)
	}
	return h, u, at[1]
}

// holds fails t unless h's unit runs program from its file, and is up or not.
func holds(t *testing.T, h Host, program string, up bool) {
	t.Helper()
	path, err := h.UnitFile(h.EngineLabel())
	if err != nil {
		t.Fatal(err)
	}
	if got, err := h.UnitProgram(path); err != nil || got != program {
		t.Errorf("the unit runs %s (%v), want %s", got, err, program)
	}
	if j, err := h.State(t.Context(), h.EngineLabel()); err != nil || !j.Enabled || (j.PID != 0) != up {
		t.Errorf("the unit is %+v (%v), want it up: %t", j, err, up)
	}
}

// A unit that runs runs again from the new path, one that is there already
// is left, and a stopped one stays stopped until it is started.
//
// What it costs when this fails: after an update the login item names a
// program that is gone, or the Engine a person stopped comes back.
func TestAMoveStartsTheUnitFromTheNewPath(t *testing.T) { //nolint:paralleltest // serial: installed sets the environment
	h, u, other := installed(t)
	own := u.Skein
	u.Skein = other
	for _, want := range []bool{true, false} {
		if moved, err := h.Move(t.Context(), u); err != nil || moved != want {
			t.Errorf("moved %t, %v, want %t", moved, err, want)
		}
		holds(t, h, other, true)
	}
	p, err := h.loadable(u.Label)
	if err != nil {
		t.Fatal(err)
	}
	if err := gp.Stop(t.Context(), p, h.Run); err != nil {
		t.Fatal(err)
	}
	u.Skein = own
	if moved, err := h.Move(t.Context(), u); err != nil || !moved {
		t.Errorf("stopped: moved %t, %v", moved, err)
	}
	holds(t, h, own, false)
	if err := h.Start(t.Context(), u.Label); err != nil {
		t.Fatal(err)
	}
	holds(t, h, own, true)
}

// On macOS an Engine told to stop ends by itself and launchd goes on holding
// its label: the move leaves it down, and a start brings up the new program.
//
// What it costs when this fails: skein engine restart after an update ends
// with no Engine, and every agent's tool call is refused.
func TestAMoveOfAnEngineThatEndedLeavesItToTheStart(t *testing.T) {
	drives(t, spec.ManagerLaunchd)
	h, u, other := installed(t)
	p, err := h.loadable(u.Label)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("SKEIN_FAKE_LAUNCHCTL_PAUSED", "1") // a kickstart then leaves the label held and nothing running
	if err := gp.Restart(t.Context(), p, h.Run); err != nil {
		t.Fatal(err)
	}
	if j, err := h.State(t.Context(), u.Label); err != nil || !j.Installed || j.Phase != spec.PhaseStopped {
		t.Fatalf("the unit is %+v (%v), want it held and stopped", j, err)
	}
	t.Setenv("SKEIN_FAKE_LAUNCHCTL_PAUSED", "")
	u.Skein = other
	if moved, err := h.Move(t.Context(), u); err != nil || !moved {
		t.Errorf("moved %t, %v", moved, err)
	}
	holds(t, h, other, false)
	if err := h.Start(t.Context(), u.Label); err != nil {
		t.Fatal(err)
	}
	holds(t, h, other, true)
}
