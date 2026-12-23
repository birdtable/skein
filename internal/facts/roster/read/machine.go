package read

import (
	"errors"
	"path/filepath"

	"github.com/birdtable/go-files/appdirs"

	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// MachineFileName is the machine file's name in skein's config folder.
const MachineFileName = "machine.toml"

// errNoConfigDir is a home and environment that name no config folder.
var errNoConfigDir = errors.New("skein's config folder is not known")

// MachinePath is machine.toml in skein's config folder on the system goos,
// for the person whose home folder is home, with getenv reading their
// environment: ${XDG_CONFIG_HOME:-~/.config}/skein/machine.toml. A variable
// that is not an absolute path reads as unset, as the XDG spec says, and a
// home that is not one is an error, since no folder is named under it.
func MachinePath(goos, home string, getenv func(string) string) (string, error) {
	f, err := appdirs.For(goos, names.Tool, home, getenv, appdirs.XDG)
	if err != nil && !errors.Is(err, appdirs.ErrRun) {
		return "", err
	}
	if f.Config == "" {
		return "", errNoConfigDir
	}
	return filepath.Join(f.Config, MachineFileName), nil
}

// Machine is machine.toml read as a Doc of the machine level, from where
// MachinePath says. A machine with no machine.toml is Doc{Missing: true}
// and no error, since that is no fault; a file over MaxFile bytes is an
// error naming it, and a syntax error is one that begins path:line.
func Machine(goos, home string, getenv func(string) string) (spec.Doc, error) {
	path, err := MachinePath(goos, home, getenv)
	if err != nil {
		return spec.Doc{Level: MachineLevel}, err
	}
	return File(path, MachineLevel)
}
