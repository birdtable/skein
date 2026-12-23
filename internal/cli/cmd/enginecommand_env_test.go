package cmd

import (
	"context"
	"errors"
	"os"
	"slices"
	"testing"

	"github.com/birdtable/go-files/appdirs"

	"github.com/birdtable/skein/internal/app/engine"
	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/kernel/environ"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// A Command that carries its caller's environment reads skein's folders, the
// runtime's home and the account switcher's folder in it, one caller after
// another, and one that carries none reads its worker's.
//
// What it costs when this fails: a start handed on by one person places the
// agent in another's config home, on another's account.
func TestACommandReadsItsFoldersInItsCallersEnvironment(t *testing.T) {
	own, one, two := isolate.TempDir(t), isolate.TempDir(t), isolate.TempDir(t)
	homeVar := spec.Wired.Runtime("").Env.EnvSettings()[1]
	t.Setenv(homeVar, own)
	t.Setenv("SKEIN_CSWAP_DIR", own)
	d := envDirs(t)
	swap(t, &ReadDirsIn, func(getenv func(string) string) (paths.Dirs, error) {
		in := d
		in.Data = getenv("SKEIN_CSWAP_DIR")
		return in, nil
	})
	var read []string
	swapRun(t, names.VerbStart, func(ctx context.Context, _ string, _ map[string]string) int {
		folders, code := readFolders(ctx)
		switcher, err := switcherIn(ctx)
		if err != nil {
			t.Error(err)
		}
		read = append(read, folders.Data, runtimeHome(ctx, folders.Home), switcher)
		return code
	})
	do := commandDo(&crew{Dirs: d}, "")
	for _, home := range []string{one, two, own} {
		c := spec.EngineCommand{Command: names.VerbStart, Args: map[string]string{argConfig: d.Config, argRuntimeHome: home}}
		if home != own {
			c.Env = map[string]string{homeVar: home, "SKEIN_CSWAP_DIR": home}
		}
		if a := do(t.Context(), c); a.Declined != "" || a.Code != 0 {
			t.Fatalf("the Command of %s: %+v", home, a)
		}
	}
	if want := []string{one, one, one, two, two, two, d.Data, own, own}; !slices.Equal(read, want) {
		t.Errorf("the Commands read\n%q, want each its caller's\n%q", read, want)
	}
	defer environ.MustBeCarried()()
	if _, _, _, err := machineHomesIn(t.Context(), d); !errors.Is(err, environ.ErrNotCarried) {
		t.Errorf("the config homes of no fleet, in a process of several: %v", err)
	}
}

// Work whose context carries a fleet's environment reads skein's folders in
// it, before any Command has read them, and in a process of several fleets
// work that carries none is refused its folders, not handed the process's.
//
// What it costs when this fails: inside the Engine one fleet's round reads
// and writes another person's state folder, and its agents start on it.
func TestFoldersAreTheCarriedEnvironmentsAndNeverTheProcesssForSeveralFleets(t *testing.T) { //nolint:paralleltest // serial: it says the process works for several fleets
	src, err := appdirs.Sources(appdirs.XDG)
	if err != nil {
		t.Fatal(err)
	}
	home, state := isolate.TempDir(t), isolate.TempDir(t)
	vars := []string{appdirs.HomeVar + "=" + home}
	if src.State != "" {
		vars = append(vars, src.State+"="+state)
	}
	want, err := ReadDirsIn(func(name string) string {
		return map[string]string{appdirs.HomeVar: home, src.State: state}[name]
	})
	if err != nil {
		t.Fatal(err)
	}
	fleet := environ.With(t.Context(), "", vars)
	if d, err := foldersOr(fleet); err != nil || d.State != want.State || d.Home != home {
		t.Errorf("a fleet's work reads state %q and home %q, %v; want its own, %q and %q", d.State, d.Home, err, want.State, home)
	}
	defer environ.MustBeCarried()()
	if d, err := foldersOr(fleet); err != nil || d.State != want.State {
		t.Errorf("in a process of several, a fleet's work reads state %q, %v; want its own, %q", d.State, err, want.State)
	}
	if d, err := foldersOr(t.Context()); !errors.Is(err, environ.ErrNotCarried) {
		t.Errorf("work of no fleet reads state %q, %v; want it refused", d.State, err)
	}
	if d, unread := FoldersOrUnread(); unread == "" || d.State != "" {
		t.Errorf("a run's own folders in a process of several fleets: state %q, unread %q; want them unread", d.State, unread)
	}
	if _, code := capture(t, func() int { _, code := ReadFolders(); return code }); code == 0 {
		t.Error("a command a person runs reads the process's folders in a process of several fleets")
	}
}

// rootIn is git, recording the variable name each Root is read with.
type rootIn struct {
	spec.Git
	name string
	read []string
}

func (g *rootIn) Root(ctx context.Context, _ string) (string, error) {
	e, err := environ.From(ctx)
	g.read = append(g.read, e.Get(g.name))
	return "", errors.Join(err, errors.New("no root is needed"))
}

// Whether a folder is untrusted is read by git in the environment of the
// work that asks, as the config homes it is looked up in are.
//
// What it costs when this fails: git answers from another person's config, a
// folder reads as trusted or not by the wrong one, and an agent sits at
// Claude's trust dialog with nobody told.
func TestAFoldersTrustIsReadInTheEnvironmentOfTheWorkThatAsks(t *testing.T) {
	const name = "SKEIN_TEST_WHOSE"
	t.Setenv(name, "the process's")
	git := &rootIn{Git: GitRead, name: name}
	swap(t, &GitRead, spec.Git(git))
	ctx, err := environ.Over(t.Context(), map[string]string{name: "acme's"})
	if err != nil {
		t.Fatal(err)
	}
	if root := untrusted(ctx, envDirs(t), isolate.TempDir(t)); root != "" {
		t.Errorf("untrusted at %q with no root read", root)
	}
	if want := []string{"acme's"}; !slices.Equal(git.read, want) {
		t.Errorf("git read the root with %s as %q, want %q", name, git.read, want)
	}
}

// A Command that carries its caller's environment is still run by its
// fleet's worker: work under it has no Engine's door for its fleet, in the
// worker's own process as in a process of several fleets, and has one for
// another fleet's.
//
// What it costs when this fails: a command run inside a Command is handed to
// the Engine, which hands it to the worker that waits on it, and neither
// ends.
func TestACommandInItsCallersEnvironmentIsStillItsFleetsWorkers(t *testing.T) {
	home := isolate.TempDir(t)
	homeVar := spec.Wired.Runtime("").Env.EnvSettings()[1]
	d := envDirs(t)
	swap(t, &ReadDirsIn, func(func(string) string) (paths.Dirs, error) { return d, nil })
	swap(t, &EngineDoor, func(string) spec.EngineDoor { return &fakeDoor{} })
	fleet := func(name string) *crew {
		return &crew{Dirs: d, Roster: &formation.Formation{Project: name}}
	}
	ran := 0
	swapRun(t, names.VerbPark, func(ctx context.Context, _ string, _ map[string]string) int {
		ran++
		if e, err := environ.From(ctx); err != nil || e.Get(homeVar) != home {
			t.Errorf("the Command runs with %s=%q, %v; want its caller's, %q", homeVar, e.Get(homeVar), err, home)
		}
		if commandDoor(ctx, fleet("acme")) != nil {
			t.Error("a command inside acme's Command would hand acme's work to the Engine, which waits on this worker")
		}
		if commandDoor(ctx, fleet("tidy")) == nil {
			t.Error("acme's worker takes itself for tidy's")
		}
		return 0
	})
	c := spec.EngineCommand{Command: names.VerbPark, Args: map[string]string{argConfig: d.Config, argRuntimeHome: home}, Env: map[string]string{homeVar: home}}
	do := func(ctx context.Context) {
		t.Helper()
		if a := commandDo(&crew{Dirs: d}, "")(ctx, c); a.Declined != "" || a.Code != 0 {
			t.Errorf("the Command: %+v", a)
		}
	}
	t.Setenv(engineFleetVar, "acme") // the Engine started it
	do(t.Context())

	vars := engine.WorkerEnv(os.Environ(), spec.Fleet{Name: "acme"}, engineFleetVar) // not a child's environment
	t.Setenv(engineFleetVar, "")
	t.Cleanup(environ.MustBeCarried())
	do(environ.With(t.Context(), home, vars))
	if ran != 2 {
		t.Errorf("%d of the two Commands ran", ran)
	}
}
