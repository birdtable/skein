// Package dirs fills paths.Dirs from go-files appdirs (#3455): skein's
// config, state, cache, run and data folders, in the XDG layout on Linux and
// macOS, as skein has always kept them, and under LOCALAPPDATA on Windows.
// It reads nothing of the process: the entry, cmd/skein, hands it the
// environment, once, and ReadHere reads the home from it.
package dirs

import (
	"errors"
	"path/filepath"

	"github.com/birdtable/go-files/appdirs"

	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/paths"
)

// Read is skein's folders on the system goos, for the person whose home
// folder is home, with getenv reading their environment. A variable that is
// not an absolute path reads as unset, as the XDG spec says, and a home that
// is not one is refused: appdirs names no folder under it. Run is "" where
// XDG_RUNTIME_DIR is unset, and the other folders are given. RealHome is
// the home by its real path, links followed, so Tilde knows a path under the
// folder a linked home points at (#3519); "" where the home can't be
// resolved, which is no error: Tilde then reads the home as written.
func Read(goos, home string, getenv func(string) string) (paths.Dirs, error) {
	f, err := appdirs.For(goos, names.Tool, home, getenv, appdirs.XDG)
	return of(home, f, err)
}

// ReadHere is Read on the system skein is built for, with the home read from
// getenv as os.UserHomeDir reads it there (appdirs.HomeVar: HOME on Unix,
// USERPROFILE on Windows), so the entry hands in its environment alone and
// names no system. A nil getenv reads every variable as unset, and so no home.
func ReadHere(getenv func(string) string) (paths.Dirs, error) {
	home := ""
	if getenv != nil {
		home = getenv(appdirs.HomeVar)
	}
	f, err := appdirs.HereWith(names.Tool, appdirs.XDG, getenv)
	return of(home, f, err)
}

// of is the Dirs of appdirs' answer f for home, past ErrRun, which leaves Run
// "" and the other folders given.
func of(home string, f appdirs.Folders, err error) (paths.Dirs, error) {
	if err != nil && !errors.Is(err, appdirs.ErrRun) {
		return paths.Dirs{}, err
	}
	return paths.Dirs{Home: home, RealHome: realHome(home), Config: f.Config, State: f.State, Cache: f.Cache, Run: f.Run, Data: f.Data}, nil
}

// realHome is home by its real path where that differs from home as written,
// else "": a home that is no link, or one that can't be resolved.
func realHome(home string) string {
	r, err := filepath.EvalSymlinks(home)
	if err != nil || r == filepath.Clean(home) {
		return ""
	}
	return r
}

// Sockets is the folder skein's sockets go in, short enough for a socket's
// path, which macOS holds to 104 bytes and Linux to 108: d's Run, where the
// system gives one ($XDG_RUNTIME_DIR/skein), else this account's own temp
// folder for skein (appdirs.Temp: <TMPDIR>/skein-<uid>, made 0700 where it
// is not there). Never under the state folder, which can be deeper. Ask
// again at each use: Temp's answer is judged once and not kept.
func Sockets(d paths.Dirs) (string, error) {
	if d.Run != "" {
		return d.Run, nil
	}
	return appdirs.Temp(names.Tool)
}
