package engine

import (
	"context"
	"errors"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/birdtable/go-files/appdirs"
	"github.com/birdtable/go-proc/proc"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// svc is a host that holds the unit files units, each label's job in jobs,
// and fails a State with stateErr.
type svc struct {
	spec.Service
	units    []string
	jobs     map[string]spec.ServiceJob
	stateErr error
}

func (svc) Label(project string) string { return "dev.skein." + project }
func (svc) EngineLabel() string         { return "dev.skein.engine" }
func (s svc) Units() ([]string, error)  { return s.units, nil }
func (svc) UnitFile(label string) (string, error) {
	return "/h/units/" + label + ".unit", nil
}

func (s svc) State(_ context.Context, label string) (spec.ServiceJob, error) {
	return s.jobs[label], s.stateErr
}

func (svc) UnitPath(skein, path string, _ ...string) string {
	return filepath.Dir(skein) + ":" + path + ":/os/bin"
}

// list is a FleetList that holds fleets.
type list struct {
	spec.FleetList
	fleets []spec.Fleet
}

func (l list) Read(context.Context) ([]spec.Fleet, error) { return l.fleets, nil }

// The Engine's unit runs skein-engine, with no argument, in the Engine's
// folder, logging there; the program is beside skein, with its extension; with nothing of a
// fleet's own.
//
// What it costs when this fails: the login unit runs the wrong line, or
// setup takes the view's unit for a fleet's and removes it.
func TestTheEnginesUnitAndTheUnitsFromBeforeIt(t *testing.T) {
	t.Parallel()
	h := svc{units: []string{"dev.skein.engine", "dev.skein.acme", "dev.skein.view", "com.other.thing", "dev.skein.tidy"}}
	off := spec.ServiceRestart{Off: true}
	unit, err := h.UnitFile("dev.skein.engine")
	if err != nil {
		t.Fatal(err)
	}
	path, u, err := Unit(h, "/s/skein", Programs{Skein: "/box/b/skein", Engine: "/box/bin/skein-engine", GitFolder: "/box/g/bin"}, map[string]string{appdirs.HomeVar: "/h"}, off)
	if err != nil || path != unit || u.Label != "dev.skein.engine" || u.Title != "Skein Engine" ||
		u.Dir != filepath.FromSlash("/s/skein/engine") || u.Log != filepath.FromSlash("/s/skein/engine/engine-panic.log") || u.Args == nil || len(u.Args) != 0 || u.Skein != "/box/bin/skein-engine" ||
		u.Env["PATH"] != filepath.Dir("/box/b/skein")+":/box/g/bin:/os/bin" || u.Env[spec.EngineServiceEnv] != "1" || u.Restart != off {
		t.Errorf("Unit = %s, %+v, %v", path, u, err)
	}
	for _, name := range []string{proc.LocalFileName("skein"), "skein-v1.2"} {
		skein, want := filepath.Join("/box/b", name), filepath.Join("/box/b", proc.LocalFileName("skein-engine"))
		if got := Beside(skein); got != want {
			t.Errorf("Beside(%s) = %s, want %s", skein, got, want)
		}
	}
	if _, _, err := Unit(h, "", Programs{Skein: "/box/bin/skein", Engine: "/box/bin/skein-engine"}, nil, spec.ServiceRestart{}); err == nil {
		t.Error("a unit with no state folder to log in")
	}
}

// movesState is the variable that moves skein's state folder on this system.
func movesState(t *testing.T) string {
	t.Helper()
	f, err := appdirs.Sources(appdirs.XDG)
	if err != nil {
		t.Fatal(err)
	}
	return f.State
}

// A fleet's loop runs with the Engine's environment under the fleet's own and the fleet named; a login
// unit carries the home, what moves skein's folders and the settings asked for, and
// nothing else of the shell's, its temp folder among what is left out.
//
// What it costs when this fails: a fleet's watch runs on another fleet's
// tmux or config home, a profile's secrets go into a login unit, or an Engine
// started inside a job keeps its sockets in the temp folder that job removes.
func TestAFleetsLoopRunsWithItsOwnSettings(t *testing.T) {
	t.Parallel()
	f := spec.Fleet{Name: "acme", File: "/w/acme/skein.toml", Env: map[string]string{"PATH": "/box/acme/bin", "SKEIN_TMUX": "/box/tmux"}}
	env := WorkerEnv([]string{"PATH=/os/bin", "LANG=en", "SKEIN_ENGINE_FLEET=tidy"}, f, "SKEIN_ENGINE_FLEET")
	if want := []string{"LANG=en", "PATH=/box/acme/bin", "SKEIN_TMUX=/box/tmux", "SKEIN_ENGINE_FLEET=acme"}; !slices.Equal(env, want) {
		t.Errorf("WorkerEnv = %v, want %v", env, want)
	}
	unset := spec.Fleet{Name: "acme", Env: Unset(map[string]string{"LANG": "nl"}, "LANG", "CLAUDE_CONFIG_DIR")}
	if env := WorkerEnv([]string{"LANG=en", "CLAUDE_CONFIG_DIR=/engine"}, unset, "SKEIN_ENGINE_FLEET"); !slices.Equal(env, []string{"LANG=nl", "SKEIN_ENGINE_FLEET=acme"}) {
		t.Errorf("WorkerEnv of a caller with no CLAUDE_CONFIG_DIR = %v, want the Engine's left out", env)
	}
	state := movesState(t)
	temp, err := proc.TempEnv(proc.NeutralDir())
	if err != nil {
		t.Fatal(err)
	}
	got := Env("/h", append(temp, state+"=/s", "SKEIN_TMUX=/box/tmux", "AWS_PROFILE=prod"), "SKEIN_TMUX")
	if want := map[string]string{appdirs.HomeVar: "/h", state: "/s", "SKEIN_TMUX": "/box/tmux"}; !maps.Equal(got, want) {
		t.Errorf("Env = %v, want %v", got, want)
	}
	if got := Env("/h", []string{state + "="}); !maps.Equal(got, map[string]string{appdirs.HomeVar: "/h"}) {
		t.Errorf("Env of a folder's variable set to nothing = %v, want the home alone", got)
	}
}

// What down and doctor find for a project: whether it is handed over, and
// doctor's line for each case, the running Engine's with the login
// service's limit.
//
// What it costs when this fails: down leaves the Engine loaded with no fleet,
// or doctor says a fleet's watch runs when nothing runs it.
func TestDownAndDoctorReadWhatTheHostAndTheListHold(t *testing.T) {
	t.Parallel()
	l := list{fleets: []spec.Fleet{{Name: "acme", File: "/w/acme/skein.toml"}}}
	found, err := Find(t.Context(), l, "acme")
	if err != nil || !found.Handed {
		t.Errorf("Find = %+v, %v", found, err)
	}
	if found, err := Find(t.Context(), nil, "acme"); found.Handed || err != nil {
		t.Errorf("Find with no list = %+v, %v", found, err)
	}

	d := Doctor{Found: found, Engine: "dev.skein.engine", Project: "acme", Folder: "/w/acme", Start: "skein engine start",
		Why: "watch.log says why", Login: "a login item", Installed: "/box/bin/skein-engine", From: "PATH"}
	for _, c := range []struct {
		job  spec.ServiceJob
		want string
	}{
		{spec.ServiceJob{Installed: true, Phase: spec.PhaseFailed, Reason: "exit 1"}, "dev.skein.engine is failed (exit 1): watch.log says why"},
		{spec.ServiceJob{Installed: true, PID: 7}, "dev.skein.engine is running acme's rounds; a login item"},
	} {
		d.EngineJob = c.job
		w := d.Warnings()
		if len(w) < 1 || !strings.HasPrefix(w[0], c.want) {
			t.Errorf("Warnings with %+v = %q, want %q", c.job, w, c.want)
		}
	}
	d.EngineJob = spec.ServiceJob{} // start at login is off
	if w := d.Warnings(); len(w) != 0 {
		t.Errorf("Warnings with no unit installed = %q, want none", w)
	}
	d.EngineJob = spec.ServiceJob{Installed: true, PID: 7}
	d.Program = "/box/candidate/skein-engine"
	if w := d.Warnings(); !strings.HasPrefix(w[len(w)-1], "dev.skein.engine runs /box/candidate/skein-engine, not /box/bin/skein-engine beside the installed skein") {
		t.Errorf("another skein: %q", w)
	}
	d.Program, d.Skein, d.Setup = "/box/bin/skein", "/box/bin/skein", "skein fleet init"
	if w := d.Warnings(); !strings.HasPrefix(w[len(w)-1], "dev.skein.engine runs /box/bin/skein, the installed skein, as engine run did") ||
		!strings.HasSuffix(w[len(w)-1], "skein fleet init moves it to /box/bin/skein-engine") {
		t.Errorf("the unit of engine run: %q", w)
	}
	d.Program = "/box/candidate/skein-engine"
	d.Handed = false
	if w := d.Warnings(); w[len(w)-1] != "the Engine isn't looking after acme, so nothing restarts its agents. In /w/acme, run: skein fleet start" {
		t.Errorf("not handed: %q", w)
	}
}

// The Engine's program is there only when it runs: missing, it is
// ErrNoProgram, naming where it was looked for and why go install leaves
// it out; with nothing to tell, it is unread, never there.
//
// What it costs when this fails: a login unit is written to run a program
// that is not there, and the Engine dies at every login with no line.
func TestTheEnginesProgramIsThereOnlyWhenItRuns(t *testing.T) {
	t.Parallel()
	p := filepath.Join("/box/b", "skein-engine")
	if got, err := ProgramAt(p, func(q string) bool { return q == p }); got != p || err != nil {
		t.Errorf("there: %s, %v", got, err)
	}
	_, err := ProgramAt(p, func(string) bool { return false })
	if !errors.Is(err, ErrNoProgram) || !strings.Contains(err.Error(), "skein-engine is not at "+p) || !strings.Contains(err.Error(), "go install gives skein alone") {
		t.Errorf("missing: %v", err)
	}
	if _, err := ProgramAt(p, nil); err == nil || errors.Is(err, ErrNoProgram) || !strings.Contains(err.Error(), "could not be read") {
		t.Errorf("unread: %v", err)
	}
}

// git's folder is the first absolute folder of a PATH with a git that runs.
//
// What it costs when this fails: the Engine runs a git the shell that wrote
// its unit does not.
func TestTheFirstFolderWithAGitThatRunsIsGits(t *testing.T) {
	t.Parallel()
	one, two := isolate.TempDir(t), isolate.TempDir(t)
	runs := func(p string) bool { return p == filepath.Join(two, "git") || p == "git" }
	path := strings.Join([]string{".", one, two, filepath.Join(two, "after")}, string(filepath.ListSeparator))
	if got := GitFolder(path, runs); got != two {
		t.Errorf("GitFolder = %q, want %q", got, two)
	}
	if got := GitFolder(one, runs) + GitFolder(path, nil); got != "" {
		t.Errorf("no git that runs, and nothing to ask: %q", got)
	}
}

// TestDoctorNamesEachLogWhereItIs: the Engine's log sits in its own folder
// and the crash log beside the fleet's watch.log, so a failed unit's line
// that named one beside the other would send a person to the wrong folder.
func TestDoctorNamesEachLogWhereItIs(t *testing.T) {
	t.Parallel()
	state := "state"
	want := filepath.Join(state, "engine", "engine.log") + " and " + filepath.Join(state, "acme", "watch.crash.log") + " say why"
	if got := LogsSay(state, "acme"); got != want {
		t.Errorf("LogsSay = %q, want %q", got, want)
	}
	if got := LogsSay("", "acme"); !strings.Contains(got, "the Engine's log") || !strings.Contains(got, "watch.crash.log") {
		t.Errorf("with no state folder, LogsSay = %q: it names neither log", got)
	}
}

// A caller's environment taken by a process another caller started names ""
// each variable that would be carried and the caller has not, by a
// folder's name or a setting's, and leaves what is never carried as the process has
// it.
//
// What it costs when this fails: a stop typed in one shell runs with the
// folders, or the Claude account, of another.
func TestACallersEnvironmentLeavesNothingOfAnothers(t *testing.T) {
	t.Parallel()
	state := movesState(t)
	env := map[string]string{appdirs.HomeVar: "/b"}
	others := []string{appdirs.HomeVar + "=/a", state + "=/a/state", "CLAUDE_CONFIG_DIR=/a/claude", "EDITOR=vi"}
	got := Exact(env, others, "CLAUDE_CONFIG_DIR", "TMUX_TMPDIR")
	want := map[string]string{appdirs.HomeVar: "/b", state: "", "CLAUDE_CONFIG_DIR": ""}
	if !maps.Equal(got, want) {
		t.Errorf("taken: %v, want %v", got, want)
	}
	own := map[string]string{state: "/b/state"}
	if got := Exact(own, others); !maps.Equal(got, own) {
		t.Errorf("a caller's own folder: %v, want %v", got, own)
	}
	if len(env) != 1 {
		t.Errorf("the caller's own was changed: %v", env)
	}
}
