package cmd

import (
	"cmp"
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/programs"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// itemUnit is a fake login service whose item runs a program, and which
// keeps what was done to it, in order.
type itemUnit struct {
	*fakeEngineUnit
	runs    string
	calls   []string
	moveErr error
}

func (u *itemUnit) UnitProgram(string) (string, error) { return u.runs, nil }

func (u *itemUnit) Move(_ context.Context, unit spec.ServiceUnit) (bool, error) {
	u.calls = append(u.calls, "move")
	if u.moveErr != nil {
		return false, u.moveErr
	}
	u.runs = unit.Skein
	return true, nil
}

func (u *itemUnit) Enable(_ context.Context, unit spec.ServiceUnit) error {
	u.calls, u.runs = append(u.calls, "enable"), unit.Skein
	return nil
}

func (u *itemUnit) Remove(context.Context, string) error {
	u.calls = append(u.calls, "remove")
	return nil
}

func (u *itemUnit) Start(ctx context.Context, label string) error {
	u.calls = append(u.calls, "start")
	return u.fakeEngineUnit.Start(ctx, label)
}

func (u *itemUnit) Restart(ctx context.Context, label string) error {
	u.calls = append(u.calls, "restart")
	return u.fakeEngineUnit.Start(ctx, label)
}

func (u *itemUnit) Units() ([]string, error) { return nil, nil }

// inAnApp lays a release's app and its links in a folder of its own, and is
// the link to the Engine and the program it leads to.
func inAnApp(t *testing.T) (link, program string) {
	t.Helper()
	bin, p := isolate.TempDir(t), programs.Engine()
	in := filepath.Join("skein-app", "Skein.app", "Contents", "Helpers", p.Title+".app", "Contents", "MacOS")
	if err := os.MkdirAll(filepath.Join(bin, in), 0o750); err != nil {
		t.Fatal(err)
	}
	program = filepath.Join(bin, in, p.Title)
	if err := os.WriteFile(program, nil, 0o700); err != nil {
		t.Fatal(err)
	}
	link = filepath.Join(bin, p.Name)
	if err := os.Symlink(filepath.Join(in, p.Title), link); err != nil {
		t.Fatal(err)
	}
	return link, program
}

// A login item that runs this Engine by the link an update left in the plain
// program's place is moved to the program in the app as the Engine is
// started, and to the link on the way back to a release that has no app. A
// dry run says either and moves nothing, an item that runs another Engine is
// left alone, and a move that fails stops no start.
//
// What it costs when this fails: a Mac shows the Engine by its old name for
// good, a person's trial build takes over their login item, or an older
// release's start brings the newer Engine up over databases set back for it.
func TestTheLoginItemFollowsTheApp(t *testing.T) { //nolint:paralleltest // serial: it swaps EngineDoor, launchd, Database and con.DryRun()
	unitHere(t)
	link, program := inAnApp(t)
	other := filepath.Join(isolate.TempDir(t), "skein-engine")
	if err := os.WriteFile(other, nil, 0o700); err != nil {
		t.Fatal(err)
	}
	swap(t, &Runnable, func(string) bool { return true })
	d := envDirs(t)
	d.State = isolate.TempDir(t)
	restart := func() int { return engineStop(t.Context(), d, "", true, EngineStopOptions{}) }
	start := func() int { return engineStart(t.Context(), d, "") }
	back := func() int { return engineStop(t.Context(), d, "", false, EngineStopOptions{BackTo: "v0.7.1"}) }
	refused := errors.New("the host did not take it")
	for _, c := range []struct { //nolint:paralleltest // serial: as its test
		what       string
		do         func() int
		down, dry  bool
		phase      spec.Phase // stopped where empty
		runs, then string
		calls      []string
		says       string
		err        error
	}{
		{what: "a restart after the update", do: restart, runs: link, then: program, calls: []string{"move", "start"}, says: "the login item runs"},
		{what: "a start after the update", do: start, down: true, runs: link, then: program, calls: []string{"move", "start"}, says: "the login item runs"},
		{what: "a dry run of the restart", do: restart, dry: true, runs: link, then: link, says: "the login item runs"},
		{what: "a restart after that", do: restart, runs: program, then: program, calls: []string{"restart"}},
		{what: "another Engine's item", do: restart, runs: other, then: other, calls: []string{"restart"}},
		{what: "a move the host refuses", do: restart, runs: link, then: link, calls: []string{"move", "restart"}, err: refused, says: "was not moved: the host did not take it"},
		{what: "the way back", do: back, runs: program, then: link, calls: []string{"move"}, says: "the login item runs"},
		{what: "the way back, the Engine down", do: back, down: true, runs: program, then: link, calls: []string{"move"}, says: "the login item runs"},
		{what: "the way back, the Engine failed", do: back, down: true, phase: spec.PhaseFailed, runs: program, then: link, calls: []string{"remove", "enable"}, says: "the login item runs"},
		{what: "a dry run of the way back", do: back, dry: true, runs: program, then: program, says: "the login item runs"},
		{what: "the way back, the item never moved", do: back, runs: link, then: link},
	} {
		t.Run(c.what, func(t *testing.T) {
			door := stopDoor()
			if c.down {
				door.upAt = 0
			}
			unit := &itemUnit{fakeEngineUnit: &fakeEngineUnit{job: spec.ServiceJob{Installed: true, Enabled: true, Phase: cmp.Or(c.phase, spec.PhaseStopped)}}, runs: c.runs, moveErr: c.err}
			engineHere(t, door, unit.fakeEngineUnit)
			swap(t, &launchd, func() spec.Service { return unit })
			swap(t, &Database, DatabaseProgram{
				OnDisk: func(paths.Dirs) ([]string, error) { return []string{spec.MachineDatabaseName}, nil },
				Step: func(context.Context, string, string, []string, string) ([]spec.BrokenDatabase, error) {
					return nil, nil
				},
			})
			swap(t, &EngineBeside, func(string) string { return program })
			dryRun(t, c.dry)
			out, code := capture(t, c.do)
			if code != 0 || unit.runs != c.then || !slices.Equal(unit.calls, c.calls) {
				t.Errorf("exit %d, did %q, the item runs %s, want %q and %s:\n%s", code, unit.calls, unit.runs, c.calls, c.then, out)
			}
			if c.says != "" && !strings.Contains(out, c.says) || c.says == "" && strings.Contains(out, "the login item") {
				t.Errorf("says of the item, want %q:\n%s", c.says, out)
			}
		})
	}
}
