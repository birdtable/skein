package cmd

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// engine enable and disable change whether the unit starts at login, and
// start and stop nothing: as asked already is done, a dry run writes
// nothing, and an agent is refused. On macOS a disable is kept in
// the state folder, and enable removes it.
//
// What it costs when this fails: a person who turns start at login on or
// off finds the Engine started or stopped under their agents, or nothing
// changed.
func TestEngineEnableAndDisableNeverStartOrStopTheEngine(t *testing.T) { //nolint:paralleltest // serial: it swaps launchd and con.DryRun()
	for _, c := range []struct { //nolint:paralleltest // serial, as the test
		name, who string
		on, dry   bool
		enabled   bool
		manager   spec.ServiceManager
		code      int
		say       string
		wrote     string
		off       error // what the system answers the enable
	}{
		{name: "enable, dry", on: true, dry: true, code: ending.Code(ending.NeedsYou), say: "nothing changed"},
		{name: "enable", on: true, say: "start at login is on", wrote: "enable"},
		{name: "enable, on already", on: true, enabled: true, say: "already on"},
		// A person is not told start at login is on while the system never loads it.
		{name: "enable, switched off", on: true, code: ending.Code(ending.Failed), say: "switch the unit on", wrote: "enable",
			off: fmt.Errorf("switch the unit on: %w", spec.ErrServiceSwitchedOff)},
		{name: "disable", enabled: true, manager: spec.ManagerSystemd, say: "start at login is off", wrote: "disable"},
		{name: "disable on macOS", enabled: true, manager: spec.ManagerLaunchd, say: "start at login is off", wrote: "disable"},
		{name: "disable on macOS, no unit", manager: spec.ManagerLaunchd, say: "start at login is off", wrote: "disable"},
		{name: "disable, off already", say: "already off"},
		{name: "an agent", who: "hub", on: true, code: ending.Code(ending.Refused), say: "hub is an agent"},
	} {
		t.Run(c.name, func(t *testing.T) {
			unit := &fakeEngineUnit{job: spec.ServiceJob{Enabled: c.enabled}, manager: c.manager, offErr: c.off}
			door := &fakeDoor{}
			engineHere(t, door, unit)
			programHere(t, door, nil)
			swap(t, &loginServiceHere, true)
			dryRun(t, c.dry)
			d := paths.Dirs{State: isolate.TempDir(t), Config: isolate.TempDir(t)}
			out, code := capture(t, func() int { return engineAtLogin(t.Context(), d, c.who, c.on) })
			if kept := c.manager == spec.ManagerLaunchd; heldOff(d) != kept {
				t.Errorf("kept off: %t, want %t", !kept, kept)
			}
			if code != c.code || unit.starts != 0 || unit.wrote != c.wrote || !strings.Contains(out, c.say) {
				t.Errorf("exit %d, %d starts, wrote %q; want %d, none, %q, saying %q:\n%s", code, unit.starts, unit.wrote, c.code, c.wrote, c.say, out)
			}
		})
	}
}

// On macOS, up and setup leave what a disable kept off: with no unit's
// file they install and turn it off again, a running Engine is left alone,
// and enable forgets the choice.
//
// What it costs when this fails: after a login the next up turns start at
// login on again.
func TestAMacDisableIsKept(t *testing.T) { //nolint:paralleltest // serial: it swaps launchd
	for _, c := range []struct { //nolint:paralleltest // serial, as the test
		name      string
		pid       int
		installed bool
		wrote     string
	}{
		{name: "after a login", wrote: "install disable"},
		{name: "loaded and running", installed: true, pid: 7},
	} {
		t.Run(c.name, func(t *testing.T) {
			job := spec.ServiceJob{Installed: c.installed, PID: c.pid}
			unit := &fakeEngineUnit{job: job, differs: true, manager: spec.ManagerLaunchd}
			engineHere(t, &fakeDoor{err: spec.ErrEngineDown}, unit)
			d := paths.Dirs{State: isolate.TempDir(t)}
			if err := keepOff(d, false); err != nil {
				t.Fatal(err)
			}
			out, code := capture(t, func() int {
				return runDisabled(t.Context(), d, "/box/unit", spec.ServiceUnit{Label: unit.EngineLabel()}, job)
			})
			if code != 0 || unit.starts != 0 || unit.wrote != c.wrote {
				t.Errorf("exit %d, %d starts, wrote %q; want 0, none, %q:\n%s", code, unit.starts, unit.wrote, c.wrote, out)
			}
			if err := keepOff(d, true); err != nil || heldOff(d) {
				t.Errorf("after enable: held %t, %v", heldOff(d), err)
			}
		})
	}
}

// setup runs a unit turned off at login and leaves it off: one that differs
// from this shell's is written and turned off again.
//
// What it costs when this fails: after an upgrade the old program is
// started, or a person's disable is undone.
func TestADisabledUnitIsRefreshedAndStaysDisabled(t *testing.T) { //nolint:paralleltest // serial: it swaps launchd
	for _, c := range []struct { //nolint:paralleltest // serial, as the test
		name        string
		pid, starts int
		differs     bool
		wrote       string
	}{
		{name: "current, stopped", starts: 1},
		{name: "differs, stopped", differs: true, wrote: "install disable"},
		{name: "differs, running", pid: 7, differs: true, wrote: "install disable"},
		{name: "current, running", pid: 7},
	} {
		t.Run(c.name, func(t *testing.T) {
			job := spec.ServiceJob{Installed: true, PID: c.pid, Path: "/box/unit"}
			unit := &fakeEngineUnit{job: job, differs: c.differs}
			engineHere(t, &fakeDoor{}, unit)
			d := paths.Dirs{State: isolate.TempDir(t)}
			out, code := capture(t, func() int {
				return runDisabled(t.Context(), d, job.Path, spec.ServiceUnit{Label: unit.EngineLabel()}, job)
			})
			if code != 0 || unit.starts != c.starts || unit.wrote != c.wrote {
				t.Errorf("exit %d, %d starts, wrote %q; want 0, %d, %q:\n%s", code, unit.starts, unit.wrote, c.starts, c.wrote, out)
			}
		})
	}
}

// engine logs -f prints only what follows what it has shown.
//
// What it costs when this fails: a followed log repeats itself, or drops
// lines.
func TestEngineLogsFollowPrintsOnlyWhatIsNew(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ shown, now, want []string }{
		{shown: []string{"a", "b"}, now: []string{"a", "b", "c"}, want: []string{"c"}},
		{shown: []string{"a", "b"}, now: []string{"b", "c"}, want: []string{"c"}},
		{shown: []string{"a"}, now: []string{"a"}, want: []string{}},
		{shown: []string{"a"}, now: []string{"x", "y"}, want: []string{"x", "y"}},
	} {
		if got := after(c.shown, c.now); !slices.Equal(got, c.want) {
			t.Errorf("after %v, %v is %q, want %q", c.shown, c.now, got, c.want)
		}
	}
}

// A unit the system holds switched off fails no load, since the Engine runs
// without its unit, and says what to run.
//
// What it costs when this fails: a fleet's setup fails over a login unit.
func TestASwitchedOffUnitIsSaid(t *testing.T) { //nolint:paralleltest // serial: it swaps con.DryRun()
	off := fmt.Errorf("switch the unit on: %w", spec.ErrServiceSwitchedOff)
	unit := &fakeEngineUnit{offErr: off}
	door := &fakeDoor{err: spec.ErrEngineDown}
	engineHere(t, door, unit)
	programHere(t, door, nil)
	dryRun(t, false)
	d := paths.Dirs{State: isolate.TempDir(t), Config: isolate.TempDir(t)}
	out, code := capture(t, func() int {
		return loadUnit(t.Context(), d, unit, spec.ServiceUnit{Label: unit.EngineLabel()}, false)
	})
	if code != 0 || !strings.Contains(out, "switch the unit on") || !strings.Contains(out, "engine start") {
		t.Errorf("load: exit %d:\n%s", code, out)
	}
}
