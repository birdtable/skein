package machine

import (
	"errors"
	"path/filepath"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// ConfigPath is machine.toml in skein's config folder d.Config,
// ${XDG_CONFIG_HOME:-~/.config}/skein as internal/adapters/dirs reads it,
// and an error where no config folder is known. internal/config reads it.
func ConfigPath(d paths.Dirs) (string, error) {
	if d.Config == "" {
		return "", errNoConfigDir
	}
	return filepath.Join(d.Config, "machine.toml"), nil
}

// errNoConfigDir is a Dirs with no config folder: the home and
// XDG_CONFIG_HOME were not read.
var errNoConfigDir = errors.New("skein's config folder is not known")

// ErrNoConfig is a machine with no machine.toml: read, and none written
// (spec.ErrNoMachineFile, the one error).
var ErrNoConfig = spec.ErrNoMachineFile
