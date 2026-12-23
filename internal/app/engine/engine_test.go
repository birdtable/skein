package engine

import (
	"context"
	"errors"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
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
	return "/h/Library/LaunchAgents/" + label + ".plist", nil
}

func (s svc) State(_ context.Context, label string) (spec.ServiceJob, error) {
	return s.jobs[label], s.stateErr
}

func (svc) UnitPath(skein, path string, _ ...string) string {
	return filepath.Dir(skein) + ":" + path + ":/usr/bin"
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
	path, u, err := Unit(h, "/s/skein", Programs{Skein: "/opt/b/skein", Engine: "/usr/local/bin/skein-engine", GitFolder: "/opt/g/bin"}, map[string]string{"HOME": "/h"}, off)
	if err != nil || path != "/h/Library/LaunchAgents/dev.skein.engine.plist" || u.Label != "dev.skein.engine" ||
		u.Dir != "/s/skein/engine" || u.Log != "/s/skein/engine/engine-panic.log" || u.Args == nil || len(u.Args) != 0 || u.Skein != "/usr/local/bin/skein-engine" ||
		u.Env["PATH"] != filepath.Dir("/opt/b/skein")+":/opt/g/bin:/usr/bin" || u.Env[spec.EngineServiceEnv] != "1" || u.Restart != off {
		t.Errorf("Unit = %s, %+v, %v", path, u, err)
	}
	for skein, want := range map[string]string{
		filepath.Join("/usr/local/bin", "skein"): filepath.Join("/usr/local/bin", "skein-engine"),
		filepath.Join("/opt/b", "skein.exe"):     filepath.Join("/opt/b", "skein-engine.exe"),
		filepath.Join("/opt/b", "skein-v1.2"):    filepath.Join("/opt/b", "skein-engine"),
	} {
		if got := Beside(skein); got != want {
			t.Errorf("Beside(%s) = %s, want %s", skein, got, want)
		}
	}
	if _, _, err := Unit(h, "", Programs{Skein: "/usr/local/bin/skein", Engine: "/usr/local/bin/skein-engine"}, nil, spec.ServiceRestart{}); err == nil {
		t.Error("a unit with no state folder to log in")
	}
}

// A worker runs the fleet's rounds, engine worker on its roster, with the
// Engine's environment under the fleet's own and the fleet named; a login
// unit carries HOME, the XDG folders and the settings asked for, and
// nothing else of the shell's.
//
// What it costs when this fails: a fleet's watch runs on another fleet's
// tmux or config home, or a profile's secrets go into a login unit.
func TestAWorkerRunsItsFleetsWatchWithItsOwnSettings(t *testing.T) {
	t.Parallel()
	f := spec.Fleet{Name: "acme", File: "/srv/acme/skein.toml", Env: map[string]string{"PATH": "/opt/acme/bin", "SKEIN_TMUX": "/opt/tmux"}}
	if got := strings.Join(WorkerArgs(f, "/s/acme/watch.log"), " "); got != "engine worker --apply --roster /srv/acme/skein.toml --log /s/acme/watch.log" {
		t.Errorf("WorkerArgs = %s", got)
	}
	if got := WorkerArgs(f, ""); slices.Contains(got, "--log") {
		t.Errorf("WorkerArgs with no log = %v", got)
	}
	if kept, not := WorkerArgs(spec.Fleet{Name: "tidy", File: "/srv/tidy/skein.toml", Kept: true}, ""), WorkerArgs(spec.Fleet{Name: "tidy", File: "/srv/tidy/skein.toml"}, ""); !slices.Equal(kept, not) {
		t.Errorf("WorkerArgs for a fleet the Engine keeps = %v, and for one it does not = %v, want one worker's", kept, not)
	}
	rested := spec.Fleet{Name: "tidy", File: "/srv/tidy/skein.toml", RestedAt: time.Date(2026, 12, 22, 3, 0, 0, 0, time.UTC)}
	if got := strings.Join(WorkerArgs(rested, ""), " "); got != "engine worker --apply --roster /srv/tidy/skein.toml --rested-at 2026-12-22T03:00:00Z" {
		t.Errorf("WorkerArgs after the Engine's own stop = %s", got)
	}
	env := WorkerEnv([]string{"PATH=/usr/bin", "HOME=/h", "SKEIN_ENGINE_FLEET=tidy"}, f, "SKEIN_ENGINE_FLEET")
	if want := []string{"HOME=/h", "PATH=/opt/acme/bin", "SKEIN_TMUX=/opt/tmux", "SKEIN_ENGINE_FLEET=acme"}; !slices.Equal(env, want) {
		t.Errorf("WorkerEnv = %v, want %v", env, want)
	}
	unset := spec.Fleet{Name: "acme", Env: Unset(map[string]string{"HOME": "/c"}, "HOME", "CLAUDE_CONFIG_DIR")}
	if env := WorkerEnv([]string{"HOME=/h", "CLAUDE_CONFIG_DIR=/engine"}, unset, "SKEIN_ENGINE_FLEET"); !slices.Equal(env, []string{"HOME=/c", "SKEIN_ENGINE_FLEET=acme"}) {
		t.Errorf("WorkerEnv of a caller with no CLAUDE_CONFIG_DIR = %v, want the Engine's left out", env)
	}
	got := Env("/h", []string{"XDG_STATE_HOME=/s", "XDG_EMPTY=", "SKEIN_TMUX=/opt/tmux", "AWS_PROFILE=prod"}, "SKEIN_TMUX")
	if len(got) != 3 || got["HOME"] != "/h" || got["XDG_STATE_HOME"] != "/s" || got["SKEIN_TMUX"] != "/opt/tmux" {
		t.Errorf("Env = %v", got)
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
	l := list{fleets: []spec.Fleet{{Name: "acme", File: "/srv/acme/skein.toml"}}}
	found, err := Find(t.Context(), l, "acme")
	if err != nil || !found.Handed {
		t.Errorf("Find = %+v, %v", found, err)
	}
	if found, err := Find(t.Context(), nil, "acme"); found.Handed || err != nil {
		t.Errorf("Find with no list = %+v, %v", found, err)
	}

	d := Doctor{Found: found, Engine: "dev.skein.engine", Project: "acme", Folder: "/srv/acme", Up: "skein fleet start --apply --watch",
		Why: "watch.log says why", Login: "a login item", Installed: "/usr/local/bin/skein-engine", From: "PATH"}
	for _, c := range []struct {
		job  spec.ServiceJob
		want string
	}{
		{spec.ServiceJob{}, "dev.skein.engine is not installed"},
		{spec.ServiceJob{Installed: true, Phase: spec.PhaseFailed, Reason: "exit 1"}, "dev.skein.engine is failed (exit 1): watch.log says why"},
		{spec.ServiceJob{Installed: true, PID: 7}, "dev.skein.engine is running acme's watch; a login item"},
	} {
		d.EngineJob = c.job
		w := d.Warnings()
		if len(w) < 1 || !strings.HasPrefix(w[0], c.want) {
			t.Errorf("Warnings with %+v = %q, want %q", c.job, w, c.want)
		}
	}
	d.Program = "/tmp/candidate/skein-engine"
	if w := d.Warnings(); !strings.HasPrefix(w[len(w)-1], "dev.skein.engine runs /tmp/candidate/skein-engine, not /usr/local/bin/skein-engine beside the installed skein") {
		t.Errorf("another skein: %q", w)
	}
	d.Program, d.Skein, d.Setup = "/usr/local/bin/skein", "/usr/local/bin/skein", "skein fleet init --apply"
	if w := d.Warnings(); !strings.HasPrefix(w[len(w)-1], "dev.skein.engine runs /usr/local/bin/skein, the installed skein, as engine run did") ||
		!strings.HasSuffix(w[len(w)-1], "skein fleet init --apply moves it to /usr/local/bin/skein-engine") {
		t.Errorf("the unit of engine run: %q", w)
	}
	d.Program = "/tmp/candidate/skein-engine"
	d.Handed = false
	if w := d.Warnings(); w[len(w)-1] != "the Engine isn't keeping acme: nothing restarts its agents or brings them back after a reboot. In /srv/acme, run: skein fleet start --apply --watch" {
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
	p := filepath.Join("/opt/b", "skein-engine")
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
	one, two := "/opt/one/bin", "/opt/two/bin"
	runs := func(p string) bool { return p == filepath.Join(two, "git") || p == "git" }
	path := strings.Join([]string{".", one, two, "/usr/bin"}, string(filepath.ListSeparator))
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
// each variable that would be carried and the caller has not, by an XDG_
// name or a setting's, and leaves what is never carried as the process has
// it.
//
// What it costs when this fails: a stop typed in one shell runs with the
// folders, or the Claude account, of another.
func TestACallersEnvironmentLeavesNothingOfAnothers(t *testing.T) {
	t.Parallel()
	env := map[string]string{"HOME": "/b", "XDG_STATE_HOME": "/b/state"}
	got := Exact(env, []string{"HOME=/a", "XDG_STATE_HOME=/a/state", "XDG_CACHE_HOME=/a/cache", "CLAUDE_CONFIG_DIR=/a/claude", "EDITOR=vi"}, "CLAUDE_CONFIG_DIR", "TMUX_TMPDIR")
	want := map[string]string{"HOME": "/b", "XDG_STATE_HOME": "/b/state", "XDG_CACHE_HOME": "", "CLAUDE_CONFIG_DIR": ""}
	if !maps.Equal(got, want) {
		t.Errorf("taken: %v, want %v", got, want)
	}
	if len(env) != 2 {
		t.Errorf("the caller's own was changed: %v", env)
	}
}
