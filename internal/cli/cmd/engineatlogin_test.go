package cmd

import (
	"slices"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// engine enable and disable change whether the unit starts at login, and
// start and stop nothing: as asked already is done, a dry run writes
// nothing, and an agent is refused. On macOS, disable says up and setup
// turn it on again.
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
	}{
		{name: "enable, dry", on: true, dry: true, code: ending.Code(ending.NeedsYou), say: "nothing changed"},
		{name: "enable", on: true, say: "start at login is on", wrote: "enable"},
		{name: "enable, on already", on: true, enabled: true, say: "already on"},
		{name: "disable", enabled: true, manager: spec.ManagerSystemd, say: "start at login is off", wrote: "disable"},
		{name: "disable on macOS", enabled: true, manager: spec.ManagerLaunchd, say: "turns start at login on again", wrote: "disable"},
		{name: "disable, off already", say: "already off"},
		{name: "an agent", who: "hub", on: true, code: ending.Code(ending.Refused), say: "hub is an agent"},
	} {
		t.Run(c.name, func(t *testing.T) {
			unit := &fakeEngineUnit{job: spec.ServiceJob{Enabled: c.enabled}, manager: c.manager}
			door := &fakeDoor{}
			engineHere(t, door, unit)
			programHere(t, door, nil)
			swap(t, &launchdHere, true)
			dryRun(t, c.dry)
			d := paths.Dirs{State: t.TempDir(), Config: t.TempDir()}
			out, code := capture(t, func() int { return engineAtLogin(t.Context(), d, c.who, c.on) })
			if code != c.code || unit.starts != 0 || unit.wrote != c.wrote || !strings.Contains(out, c.say) {
				t.Errorf("exit %d, %d starts, wrote %q; want %d, none, %q, saying %q:\n%s", code, unit.starts, unit.wrote, c.code, c.wrote, c.say, out)
			}
		})
	}
}

// up and setup run a unit turned off at login and leave it off: one that
// differs from this shell's is written and turned off again, a running one
// only for setup.
//
// What it costs when this fails: after an upgrade the old program is
// started, or a person's disable is undone.
func TestADisabledUnitIsRefreshedAndStaysDisabled(t *testing.T) { //nolint:paralleltest // serial: it swaps launchd
	for _, c := range []struct { //nolint:paralleltest // serial, as the test
		name          string
		pid, starts   int
		differs, keep bool
		wrote         string
	}{
		{name: "current, stopped", starts: 1},
		{name: "differs, stopped", differs: true, keep: true, wrote: "install disable"},
		{name: "differs, running, up", pid: 7, differs: true, keep: true},
		{name: "differs, running, setup", pid: 7, differs: true, wrote: "install disable"},
		{name: "current, running", pid: 7},
	} {
		t.Run(c.name, func(t *testing.T) {
			job := spec.ServiceJob{Installed: true, PID: c.pid, Path: "/box/unit"}
			unit := &fakeEngineUnit{job: job, differs: c.differs}
			engineHere(t, &fakeDoor{}, unit)
			d := paths.Dirs{State: t.TempDir()}
			out, code := capture(t, func() int {
				return runDisabled(t.Context(), d, job.Path, spec.ServiceUnit{Label: unit.EngineLabel()}, job, c.keep)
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
