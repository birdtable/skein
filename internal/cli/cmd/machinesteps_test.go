package cmd

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/birdtable/skein/internal/facts/registry"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// skein fleet start takes the machine's steps that are still missing, as on a
// second machine where fleet init never ran, says each in its dry run, and
// says none of them again once they are taken.
//
// What it costs when this fails: a cloned roster starts agents with no hooks
// and no brief, or a dry run is silent about files the real run writes (R1).
func TestAStartTakesTheMachinesStepsStillMissing(t *testing.T) { //nolint:paralleltest // serial: newProject sets the environment, and it swaps the dry run
	p := newProject(t, fmt.Sprintf(twoAgents, 2))
	d := envDirs(t)
	plugin, err := pluginDir(d)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(plugin); err != nil {
		t.Fatal(err)
	}
	fl, code := startFleet(t.Context(), p.file)
	if code != 0 {
		t.Fatalf("the fleet did not load: exit %d", code)
	}
	dryRun(t, true)
	out, _ := capture(t, func() int { return exitOf(readyForStart(t.Context(), fl)) })
	says(t, "a start's dry run", out, "would write", "hooks.json", "would register   "+fl.Roster.Project)
	if _, err := os.Stat(plugin); err == nil {
		t.Error("a dry run wrote the plugin")
	}
	con.SetDryRun(false)
	if out, code := capture(t, func() int { return exitOf(readyForStart(t.Context(), fl)) }); code != 0 {
		t.Fatalf("exit %d:\n%s", code, out)
	}
	if _, err := os.Stat(filepath.Join(plugin, "hooks", "hooks.json")); err != nil {
		t.Errorf("no plugin after a start: %v", err)
	}
	if e, ok, err := registry.Lookup(d, fl.Roster.Project); !ok || err != nil || e.File != rosterPath(fl.Roster) {
		t.Errorf("a start registered %+v, %v, %v", e, ok, err)
	}
	if out, _ := capture(t, func() int { return exitOf(readyForStart(t.Context(), fl)) }); out != "" {
		t.Errorf("a machine that is ready is made ready again:\n%s", out)
	}
}

// freshMachine gives the test skein folders of its own on every system, with
// no fleet registered and no plugin, and is where its data goes.
func freshMachine(t *testing.T) string {
	t.Helper()
	for _, v := range []string{"XDG_CONFIG_HOME", "XDG_STATE_HOME", "XDG_DATA_HOME"} {
		t.Setenv(v, isolate.TempDir(t))
	}
	t.Setenv("LOCALAPPDATA", isolate.TempDir(t)) // where Windows has them
	return envDirs(t).Data
}

// exitOf is 1 for an error, which it prints.
func exitOf(err error) int {
	if err != nil {
		con.Info("%v", err)
		return 1
	}
	return 0
}

// A start removes its own fleet's watch unit from before the Engine, after a
// dry run that says so, and leaves the Engine's and another fleet's.
//
// What it costs when this fails: a login keeps running a command skein no
// longer has, or a start takes the Engine's own unit away.
func TestAStartRemovesItsFleetsOldWatchUnitAlone(t *testing.T) { //nolint:paralleltest // serial: it swaps loginServiceHere, skeinPath and con.DryRun()
	newProject(t, fmt.Sprintf(twoAgents, 2))
	swap(t, &loginServiceHere, true)
	onlyTheFake(t)
	bin := aBinary(t)
	runsAs(t, bin)
	swap(t, &installedSkein, func(paths.Dirs) (string, string) { return bin, "the test" })
	l := launchd()
	own, other := l.Label("acme"), l.Label("tidy")
	for _, label := range []string{own, other, l.EngineLabel()} {
		u := spec.ServiceUnit{Label: label, Skein: bin, Dir: isolate.TempDir(t), Log: filepath.Join(isolate.TempDir(t), "unit.log"), Args: []string{}}
		if err := l.Install(t.Context(), u); err != nil {
			t.Fatal(err)
		}
	}
	dryRun(t, true)
	out, _ := capture(t, func() int { dropOldUnit(t.Context(), "acme"); return 0 })
	says(t, "a start's dry run", out, "would remove     "+own)
	if units, err := l.Units(); err != nil || !slices.Contains(units, own) {
		t.Fatalf("a dry run removed it: %v, %v", units, err)
	}
	con.SetDryRun(false)
	capture(t, func() int { dropOldUnit(t.Context(), "acme"); return 0 })
	units, err := l.Units()
	if err != nil || slices.Contains(units, own) || !slices.Contains(units, other) {
		t.Errorf("after a start the units are %v, %v", units, err)
	}
	if path, err := l.UnitFile(l.EngineLabel()); err != nil {
		t.Error(err)
	} else if _, err := os.Stat(path); err != nil {
		t.Errorf("the Engine's unit went too: %v", err)
	}
}
