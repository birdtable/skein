package main

import (
	"maps"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/go-files/appdirs"

	"github.com/birdtable/skein/internal/adapters/dirs"
	"github.com/birdtable/skein/internal/engine/host/door"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// homeHere is what places skein's folders under home on a system that reads
// its home from another variable than HOME, and no XDG variable either
// (appdirs.HomeVar and LOCALAPPDATA); nothing where HOME is read, so a case's
// own HOME and XDG variables stand alone there, as they always have.
func homeHere(home string) map[string]string {
	if appdirs.HomeVar == "HOME" {
		return nil
	}
	return map[string]string{appdirs.HomeVar: home, "LOCALAPPDATA": filepath.Join(home, "local")}
}

// placed is env, a case's variables with its HOME among them, with homeHere
// of that HOME added: the one environment places the case's folders under
// its home on every system. A fleet it owns has a worker process, which is
// not there: a loop in this process would wire the commands for every case
// beside it, and read the machine's own claude and tmux.
func placed(env map[string]string) map[string]string {
	maps.Copy(env, homeHere(env["HOME"]))
	env[loopsEnv] = loopsWorker
	return env
}

// placedPairs is homeHere of home as NAME=value pairs, for a built program's
// environment, and the worker process placed gives a fleet; a case of the
// loops inside sets its own (loopsInsideEnv).
func placedPairs(home string) []string {
	out := []string{loopsEnv + "=" + loopsWorker}
	for k, v := range homeHere(home) {
		out = append(out, k+"="+v)
	}
	return out
}

// stateIn is skein's state folder as an Engine reads it in the home a case
// made with built or with placed: $XDG_STATE_HOME/skein with the state home
// at home's "s", and where no XDG variable is read, the folder dirs.ReadHere
// names for the same environment.
func stateIn(t *testing.T, home string) string {
	t.Helper()
	return foldersIn(t, placed(map[string]string{"HOME": home, "XDG_STATE_HOME": filepath.Join(home, "s")})).State
}

// foldersIn is skein's folders as the Engine reads them from env
// (dirs.ReadHere), so a case writes a file where the Engine looks and joins
// no XDG variable itself: not every system reads those.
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
	if !spec.IsPipe(addr) {
		return false
	}
	if !strings.Contains(addr, `\`+door.Name+"-") {
		t.Errorf("it listens at the pipe %s, not one of the door's name %s", addr, door.Name)
	}
	t.Logf("it listens at the pipe %s: a pipe has no folder to read back, so its name alone is held", addr)
	return true
}
