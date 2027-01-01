package service

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/go-files/appdirs"
	gp "github.com/birdtable/go-proc/service"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
	"github.com/birdtable/skein/internal/tooling/standin"
)

// engineUnit is the Engine's unit as systemd names it.
const engineUnit = "skein-engine.service"

// unitFor is the made-up Engine every unit test renders.
func unitFor() spec.ServiceUnit {
	return spec.ServiceUnit{Label: engineUnit, Title: "Skein Engine", Skein: "/box/my tools/skein-engine", Dir: "/s/skein/engine",
		Log: "/s/skein/engine/engine.log", Args: []string{},
		Env: map[string]string{"PATH": "/box/my tools:/box/bin", "STATE_HOME": "/s", "ODD": `50% "off" $HELD`}}
}

// Each system's unit takes the machine owner's say on the start again: off
// leaves a unit that died stopped, and a pause is the one pause written.
// The cases of the manager here run; go-proc/service renders no other.
//
// What it costs when this fails: an Engine its owner turned off comes back,
// or one that died waits some other time.
func TestAUnitTakesTheMachinesRestart(t *testing.T) {
	t.Parallel()
	ran := 0
	for _, c := range []struct {
		m            spec.ServiceManager
		restart      spec.ServiceRestart
		holds, lacks []string
	}{
		{m: spec.ManagerSystemd, holds: []string{"Restart=on-failure\nRestartSec=60\n"}},
		{m: spec.ManagerSystemd, restart: spec.ServiceRestart{Pause: 5 * time.Minute}, holds: []string{"Restart=on-failure\nRestartSec=300\n"}},
		{m: spec.ManagerSystemd, restart: spec.ServiceRestart{Off: true}, holds: []string{"Restart=no\n", "WantedBy=default.target"}, lacks: []string{"on-failure", "RestartSec"}},
		{m: spec.ManagerLaunchd, holds: []string{"<key>KeepAlive</key>", "<integer>60</integer>"}},
		{m: spec.ManagerLaunchd, restart: spec.ServiceRestart{Pause: 5 * time.Minute}, holds: []string{"<key>KeepAlive</key>", "<integer>300</integer>"}},
		{m: spec.ManagerLaunchd, restart: spec.ServiceRestart{Off: true}, holds: []string{"<key>RunAtLoad</key>"}, lacks: []string{"KeepAlive", "SuccessfulExit", "ThrottleInterval"}},
	} {
		if c.m != manager() {
			continue
		}
		ran++
		u := unitFor()
		u.Restart = c.restart
		body := string(Host{Kind: c.m}.Unit(u))
		for _, w := range c.holds {
			if !strings.Contains(body, w) {
				t.Errorf("%s %+v lacks %q:\n%s", gp.HostManager(), c.restart, w, body)
			}
		}
		for _, w := range c.lacks {
			if strings.Contains(body, w) {
				t.Errorf("%s %+v holds %q:\n%s", gp.HostManager(), c.restart, w, body)
			}
		}
	}
	if ran == 0 {
		t.Skipf("go-proc/service drives %s here, which no case is of", gp.HostManager()) //nolint:forbidigo // tests.admission.5: a unit of another system is not rendered here
	}
}

// The systemd user unit runs the Engine, skein-engine with no argument,
// again when it fails, appends to
// its log, carries setup's environment quoted as systemd reads it back, and
// is wanted at login; its first line is skein's marker, and a project's
// watch unit from before the Engine is skein's by its own; it is held to
// its golden (SKEIN_GOLDEN=write writes it again), and the program it runs
// reads back from it.
//
// What it costs when this fails: on Linux the Engine does not come back
// after a reboot, or systemd runs a program split at a space, or skein
// cannot remove a project's unit from before the Engine.
func TestTheSystemdUnitRunsTheWatchAndKeepsItAlive(t *testing.T) {
	t.Parallel()
	if !written([]byte(watchMarker + "\n[Unit]\n")) {
		t.Error("a project's watch unit from before the Engine is not skein's")
	}
	drives(t, spec.ManagerSystemd)
	h := Host{Kind: spec.ManagerSystemd}
	if got, old := h.EngineLabel(), h.Label("acme"); got != engineUnit || old != "skein-watch-acme.service" {
		t.Errorf("the labels: %s, %s", got, old)
	}
	b := h.Unit(unitFor())
	golden := filepath.Join("testdata", engineUnit)
	if os.Getenv("SKEIN_GOLDEN") == "write" {
		if err := os.WriteFile(golden, b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatal(err)
	}
	if string(b) != string(want) {
		t.Errorf("the unit:\n%s\nwant testdata/skein-engine.service:\n%s", b, want)
	}
	if !written(b) {
		t.Error("the unit does not start with skein's marker")
	}
	path := filepath.Join(t.TempDir(), unitFor().Label)
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
	if prog, err := h.UnitProgram(path); err != nil || prog != unitFor().Skein {
		t.Errorf("the program read back: %q %v", prog, err)
	}
}

// A unit file of the watch's name that skein did not write, with no
// marker line, is refused by name and left as it is, by up's install and
// by down's removal alike.
//
// What it costs when this fails: skein overwrites or deletes a unit a
// person wrote by hand.
func TestAUnitSkeinDidNotWriteIsLeftAlone(t *testing.T) { //nolint:paralleltest // serial: the test process has one unit folder
	manages(t)
	h := Host{Kind: spec.ManagerSystemd, Run: func(context.Context, []string) ([]byte, int, error) {
		t.Error("the tool ran for a unit that is not skein's")
		return nil, 0, nil
	}}
	path, err := h.UnitFile(unitFor().Label)
	if err != nil {
		t.Fatal(err)
	}
	mine := []byte("[Service]\nExecStart=/box/bin/my-watch\n")
	putUnits(t, mine, path)
	ctx := context.Background()
	for name, err := range map[string]error{"install": h.Install(ctx, unitFor()), "remove": h.Remove(ctx, unitFor().Label)} {
		if err == nil || !strings.Contains(err.Error(), path+" is not skein's") {
			t.Errorf("%s: %v", name, err)
		}
	}
	if b, _ := os.ReadFile(path); string(b) != string(mine) {
		t.Errorf("the person's unit changed:\n%s", b)
	}
}

// fakeSystemctl points the runner at the fake systemctl, its units in a
// folder of the test's own, and the user's systemd folder in a home of the
// test's own. It returns the fake's folder.
func fakeSystemctl(t *testing.T) string {
	t.Helper()
	fake := standin.Place(t, isolate.TempDir(t), "systemctl")
	dir := t.TempDir()
	t.Setenv("SKEIN_SYSTEMCTL", fake)
	t.Setenv("SKEIN_FAKE_SYSTEMCTL_DIR", dir)
	isolate.Home(t, t.TempDir())
	at, err := appdirs.Sources(appdirs.XDG)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv(at.Config, "")
	return dir
}

// On Linux up's install writes the user unit to
// ~/.config/systemd/user and has systemctl --user enable and start it; it
// reads as running; a restart runs it again; down's removal disables it
// and deletes the file. With no user session to reach, each call fails by
// name, and nothing is written.
//
// What it costs when this fails: a Linux watch that dies stays dead, or
// down leaves it to come back at the next login.
func TestTheWatchIsAUserUnitOnLinux(t *testing.T) {
	drives(t, spec.ManagerSystemd)
	dir := fakeSystemctl(t)
	ctx := context.Background()
	h := New()
	u := unitFor()
	u.Skein = "/box/bin/skein"
	logs := filepath.Join(t.TempDir(), "skein", "engine")
	u.Log = filepath.Join(logs, "engine.log")
	before := logFolderAtLoad(t, &h, u.Log, "enable")
	if err := h.Install(ctx, u); err != nil {
		t.Fatal(err)
	}
	if !*before {
		t.Error("the service manager was asked to enable the watch before its log's folder was made: the unit dies with 209/STDOUT")
	}
	path, _ := h.UnitFile(u.Label)
	if path != filepath.Join(os.Getenv(appdirs.HomeVar), ".config", "systemd", "user", u.Label) {
		t.Errorf("the unit's file: %s", path)
	}
	if b, err := os.ReadFile(path); err != nil || string(b) != string(h.Unit(u)) {
		t.Fatalf("the unit at %s: %v", path, err)
	}
	if j, err := h.State(ctx, u.Label); err != nil || j.Phase != spec.PhaseRunning || j.PID != 4242 || j.Path != path {
		t.Errorf("installed: %+v %v", j, err)
	}
	if err := h.Restart(ctx, u.Label); err != nil {
		t.Fatal(err)
	}
	if j, _ := h.State(ctx, u.Label); j.PID == 0 || j.PID == 4242 {
		t.Errorf("after the restart: %+v", j)
	}
	if err := h.Remove(ctx, u.Label); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the unit is still there: %v", err)
	}
	if j, err := h.State(ctx, u.Label); err != nil || j.Installed {
		t.Errorf("removed: %+v %v", j, err)
	}
	calls, _ := os.ReadFile(filepath.Join(dir, "calls.log"))
	for _, want := range []string{"--user enable --now " + u.Label, "--user stop " + u.Label, "--user start " + u.Label, "--user disable " + u.Label} {
		if !strings.Contains(string(calls), want+"\n") {
			t.Errorf("no %q in:\n%s", want, calls)
		}
	}

	t.Setenv("SKEIN_FAKE_SYSTEMCTL_FAULT", "1")
	h.Check = func(context.Context, gp.Scope, gp.Runner) error { return nil }
	if _, err := h.State(ctx, u.Label); err == nil || !strings.Contains(err.Error(), "Failed to connect to bus") {
		t.Errorf("no user session: %v", err)
	}
}
