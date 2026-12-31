package main

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/go-files/appdirs"
	"github.com/birdtable/go-socket/listen"

	"github.com/birdtable/skein/internal/adapters/dirs"
	"github.com/birdtable/skein/internal/engine/host/door"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/acceptance/enginetest"
	"github.com/birdtable/skein/internal/tooling/standin"
)

// folderVars is the variable this system reads each of skein's folders from.
// Where it keeps several of them under one variable, those fields are equal.
func folderVars(t *testing.T) appdirs.Folders {
	t.Helper()
	vars, err := appdirs.Sources(appdirs.XDG)
	if err != nil {
		t.Fatalf("the variables skein's folders are read from: %v", err)
	}
	return vars
}

// envIn is the environment an Engine of a case's own reads, and nothing
// else: home, with the state, config, data and run folders at its "s", "c",
// "d" and "r". Where one variable places several of them, it is the state
// folder's, so that all of them are under home on every system.
func envIn(t *testing.T, home string) map[string]string {
	t.Helper()
	vars := folderVars(t)
	env := map[string]string{appdirs.HomeVar: home}
	for _, folder := range [][2]string{{vars.State, "s"}, {vars.Config, "c"}, {vars.Data, "d"}, {vars.Run, "r"}} {
		if _, placed := env[folder[0]]; !placed {
			env[folder[0]] = filepath.Join(home, folder[1])
		}
	}
	return env
}

// noLoop is a fleet's loop, for a run in the test's own process, that makes no
// round: skein's own would wire the commands for every case beside it, and
// read the machine's claude and tmux.
func noLoop(loopsWiring) fleetLoop {
	return fleetLoop{run: func(ctx context.Context, _ spec.Fleet) error { <-ctx.Done(); return nil }, flush: func(context.Context) {}}
}

// placedPairs is envIn of home as NAME=value pairs, for a built program's
// environment, and what its loops run under home in place of the machine's
// own claude, tmux and Superset. The skein-database it starts is ended with t.
func placedPairs(t *testing.T, home string) []string {
	t.Helper()
	state := stateIn(t, home)
	t.Cleanup(func() { enginetest.EndDatabase(t, state) })
	out := []string{"SKEIN_FAKE_TMUX_DIR=" + filepath.Join(home, "faketmux")}
	for _, program := range []string{"claude", "superset", "tmux"} {
		out = append(out, "SKEIN_"+strings.ToUpper(program)+"="+standin.Place(t, home, program))
	}
	for k, v := range envIn(t, home) {
		out = append(out, k+"="+v)
	}
	return out
}

// stateIn is skein's state folder as an Engine reads it in the home a case
// made with built or gave envIn: the folder dirs.ReadHere names for the same
// environment.
func stateIn(t *testing.T, home string) string {
	t.Helper()
	return foldersIn(t, envIn(t, home)).State
}

// foldersIn is skein's folders as the Engine reads them from env
// (dirs.ReadHere), so a case writes a file where the Engine looks and joins
// no folder's variable itself: each system reads its own.
func foldersIn(t *testing.T, env map[string]string) paths.Dirs {
	t.Helper()
	d, err := dirs.ReadHere(func(k string) string { return env[k] })
	if err != nil {
		t.Fatalf("skein's folders under %v: %v", env, err)
	}
	return d
}

// aPipe is whether addr, where an Engine said it listens, is a named pipe,
// which go-socket gives where a system has no socket's path. A pipe is no
// file in a folder: go-socket names it for the door's folder by a digest of
// its own, so a case that holds a socket to its folder holds a pipe to the
// door's name alone, and its log says so.
func aPipe(t *testing.T, addr string) bool {
	t.Helper()
	if !listen.IsPipe(addr) {
		return false
	}
	if !strings.Contains(addr, `\`+door.Name+"-") {
		t.Errorf("it listens at the pipe %s, not one of the door's name %s", addr, door.Name)
	}
	t.Logf("it listens at the pipe %s: a pipe has no folder to read back, so its name alone is held", addr)
	return true
}
