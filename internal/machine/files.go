package machine

import (
	"io/fs"
	"os"
	"time"

	"github.com/birdtable/skein/internal/kernel/keyclass"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/starter"
	"github.com/birdtable/skein/internal/kernel/tomllines"
)

// Files is the build's spec.ConfigFiles: the trusted reads of the OS
// reader, machine.toml read and checked here, and the starter kinds the
// binary carries. The roster's reader and its checks take it handed in, so
// they import none of them.
type Files struct {
	starter.Kinds
	tomllines.Reader
}

// Read is ReadTrusted.
func (Files) Read(path string, limit int64) ([]byte, error) { return ReadTrusted(path, limit) }

// List is ConfigFiles.
func (Files) List(dir string) ([]string, error) { return ConfigFiles(dir) }

// Machine is ReadConfig: spec.ErrNoMachineFile when there is no
// machine.toml at path.
func (Files) Machine(path string) (spec.MachineFile, error) {
	c, err := ReadConfig(path)
	if err != nil {
		return nil, err
	}
	return c, nil
}

// Stat is os.Stat.
func (Files) Stat(path string) (fs.FileInfo, error) { return os.Stat(path) }

// Wire wires Files as the build's spec.ConfigFiles, and returns what puts
// back the one wired before.
func Wire() func() { return spec.RegisterConfigFiles(Files{}) }

// Of is the machine file the config tree read, as this package's own type:
// the empty Config when the tree read none.
func Of(f spec.MachineFile) Config {
	c, _ := f.(Config) //nolint:errcheck // a tree that read no machine.toml holds none, read as the empty Config
	return c
}

// MachineCap is [cap].
func (c Config) MachineCap() *int { return c.Cap }

// MachineClones is [clones].
func (c Config) MachineClones() map[string]string { return c.Clones }

// MachineUnknown is each key the file holds that skein does not know.
func (c Config) MachineUnknown() []keyclass.Unknown { return c.Unknown }

// StatusTimeout is [git] status_timeout as written, the time it is read
// as, and MaxStatusTimeout.
func (c Config) StatusTimeout() (said string, read, longest time.Duration) {
	return c.Git.StatusTimeout, c.Git.Timeout(), MaxStatusTimeout
}
