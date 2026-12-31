package isolate

import (
	"testing"

	"github.com/birdtable/go-files/appdirs"
)

// FolderVars is the environment variable that moves each folder skein keeps
// its files in on the system the test runs on: a variable each in the XDG
// layout, and one for all of them on Windows, so two fields may name one
// variable.
func FolderVars() appdirs.Folders {
	vars, err := appdirs.Sources(appdirs.XDG)
	if err != nil {
		panic(err) //nolint:forbidigo // the layout is one appdirs has, and the system one skein is built for
	}
	return vars
}

// Folders makes the config, state, cache and data folders a program reads its
// own under new empty ones of t's, for the rest of t, on whichever system it
// runs, and is those four. Two of them are one folder where one variable moves
// both. A test that names the variables itself keeps the folders of whoever
// runs it on a system that reads others, which gate oswords refuses. Run stays
// as it is: a socket's path is held to a length t's own folder may pass.
func Folders(t testing.TB) appdirs.Folders {
	t.Helper()
	vars, made := FolderVars(), map[string]string{}
	own := func(name string) string {
		if made[name] == "" {
			made[name] = TempDir(t)
			t.Setenv(name, made[name])
		}
		return made[name]
	}
	return appdirs.Folders{Config: own(vars.Config), State: own(vars.State), Cache: own(vars.Cache), Data: own(vars.Data)}
}
