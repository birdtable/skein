package cmd

import (
	"cmp"
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// itemUnit is a fake login service whose item runs a program, and which
// keeps what was written over it, in order.
type itemUnit struct {
	*fakeEngineUnit
	runs  string
	calls []string
}

func (u *itemUnit) UnitProgram(string) (string, error) { return u.runs, nil }

func (u *itemUnit) Install(_ context.Context, unit spec.ServiceUnit) error {
	u.calls, u.runs = append(u.calls, "install"), unit.Skein
	u.door.upAt = u.door.ups + 1 // launchd runs what it takes
	return nil
}

func (u *itemUnit) Enable(_ context.Context, unit spec.ServiceUnit) error {
	u.calls, u.runs = append(u.calls, "enable"), unit.Skein
	return nil
}

func (u *itemUnit) Remove(context.Context, string) error {
	u.calls = append(u.calls, "remove")
	return nil
}

// inAnApp lays a release's app and its links in a folder of its own, and is
// the link to the Engine and the program it leads to.
func inAnApp(t *testing.T) (link, program string) {
	t.Helper()
	bin := isolate.TempDir(t)
	in := filepath.Join("skein-app", "Skein.app", "Contents", "Programs")
	if err := os.MkdirAll(filepath.Join(bin, in), 0o750); err != nil {
		t.Fatal(err)
	}
	program = filepath.Join(bin, in, "Skein Engine")
	if err := os.WriteFile(program, nil, 0o700); err != nil {
		t.Fatal(err)
	}
	link = filepath.Join(bin, "skein-engine")
	if err := os.Symlink(filepath.Join(in, "Skein Engine"), link); err != nil {
		t.Fatal(err)
	}
	return link, program
}

// A login item that runs this Engine by the link an update left in the plain
// program's place is written again as the Engine is started, and by its plain
// name on the way back to a release that has no app. A dry run says either
// and writes nothing, and an item that runs another Engine is left alone.
//
// What it costs when this fails: a Mac shows the Engine by its old name for
// good, a person's trial build takes over their login item, or an older
// release's start brings the newer Engine up over databases set back for it.
func TestTheLoginItemFollowsTheApp(t *testing.T) { //nolint:paralleltest // serial: it swaps EngineDoor, launchd, Database and con.DryRun()
	unitHere(t)
	link, program := inAnApp(t)
	other := filepath.Join(isolate.TempDir(t), "skein-engine")
	swap(t, &Runnable, func(string) bool { return true })
	plain := filepath.Join(isolate.TempDir(t), "skein-engine")
	old := filepath.Join(filepath.Dir(plain), "skein-app", "Skein.app", "Contents", "Programs", "Skein Engine")
	d := envDirs(t)
	d.State = isolate.TempDir(t)
	restart := func() int { return engineStop(t.Context(), d, "", true, EngineStopOptions{}) }
	start := func() int { return engineStart(t.Context(), d, "") }
	back := func() int { return engineStop(t.Context(), d, "", false, EngineStopOptions{BackTo: "v0.7.1"}) }
	for _, c := range []struct { //nolint:paralleltest // serial: as its test
		what       string
		do         func() int
		down, dry  bool
		unloaded   bool // turned on since the last login
		runs, then string
		beside     string // this skein's Engine, program where empty
		calls      []string
		says       bool
	}{
		{what: "a restart after the update", do: restart, runs: link, then: program, calls: []string{"install"}, says: true},
		{what: "a start after the update", do: start, down: true, runs: link, then: program, calls: []string{"install"}, says: true},
		{what: "a dry run of the restart", do: restart, dry: true, runs: link, then: link, says: true},
		{what: "a restart, the item not loaded", do: restart, unloaded: true, runs: link, then: program, calls: []string{"enable"}, says: true},
		{what: "the way back, the item not loaded", do: back, unloaded: true, runs: program, then: link, calls: []string{"enable"}, says: true},
		{what: "a restart after that", do: restart, runs: program, then: program},
		{what: "another Engine's item", do: restart, runs: other, then: other},
		{what: "plain programs put over the links", do: restart, beside: plain, runs: old, then: plain, calls: []string{"install"}, says: true},
		{what: "the way back", do: back, runs: program, then: link, calls: []string{"remove", "enable"}, says: true},
		{what: "the way back, the Engine down", do: back, down: true, runs: program, then: link, calls: []string{"remove", "enable"}, says: true},
		{what: "a dry run of the way back", do: back, dry: true, runs: program, then: program, says: true},
		{what: "the way back, the item never moved", do: back, runs: link, then: link},
	} {
		t.Run(c.what, func(t *testing.T) {
			door := stopDoor()
			if c.down {
				door.upAt = 0
			}
			unit := &itemUnit{fakeEngineUnit: &fakeEngineUnit{job: spec.ServiceJob{Installed: !c.unloaded, Enabled: true, Phase: spec.PhaseStopped}}, runs: c.runs}
			engineHere(t, door, unit.fakeEngineUnit)
			swap(t, &launchd, func() spec.Service { return unit })
			swap(t, &Database, DatabaseProgram{
				OnDisk: func(paths.Dirs) ([]string, error) { return []string{spec.MachineDatabaseName}, nil },
				Step: func(context.Context, string, string, []string, string) ([]spec.BrokenDatabase, error) {
					return nil, nil
				},
			})
			swap(t, &EngineBeside, func(string) string { return cmp.Or(c.beside, program) })
			swap(t, &RunEngine, func(string, string, []string) (spec.EngineStarted, error) {
				door.upAt = door.ups + 1
				return spec.EngineStarted{PID: 42}, nil
			})
			dryRun(t, c.dry)
			out, code := capture(t, c.do)
			if code != 0 || unit.runs != c.then || !slices.Equal(unit.calls, c.calls) {
				t.Errorf("exit %d, wrote %q, the item runs %s, want %q and %s:\n%s", code, unit.calls, unit.runs, c.calls, c.then, out)
			}
			if said := strings.Contains(out, "the login item runs"); said != c.says {
				t.Errorf("says the item is written: %t:\n%s", said, out)
			}
		})
	}
}
