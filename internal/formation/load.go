package formation

// The roster's file read from where it is, with the machine's clones.

import (
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"strings"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// Load reads and checks the formation file at path, with machine.toml's
// [clones] from d's config folder. A file it cannot read is an error naming
// the file and the line, never the defaults.
func Load(d paths.Dirs, path string) (*Formation, error) {
	files, err := spec.WiredConfigFiles()
	if err != nil {
		return nil, err
	}
	b, err := files.Read(path, maxFile)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, &NoRosterError{Path: path}
	}
	if big := (*spec.TooBig)(nil); errors.As(err, &big) {
		big.Path = filepath.Base(path) // named as the config tree names it
	}
	if err != nil {
		return nil, err
	}
	f, err := Parse(path, b)
	if err == nil {
		f.Clones = machineClones(files, d)
	}
	return f, err
}

// maxFile is the most of a roster file read, as machine.toml's reader holds
// its own.
const maxFile = 1 << 20

// machineClones is machine.toml's [clones] in d's config folder, nil where
// it can't be read: config.Load is what says a machine.toml does not read.
func machineClones(files spec.ConfigFiles, d paths.Dirs) map[string]string {
	if d.Config == "" {
		return nil
	}
	c, err := files.Machine(filepath.Join(d.Config, "machine.toml"))
	if err != nil {
		return nil
	}
	return c.MachineClones()
}

// A NoRosterError is a roster file that is not there.
type NoRosterError struct{ Path string }

func (e *NoRosterError) Error() string {
	abs, err := filepath.Abs(e.Path)
	if err != nil {
		abs = e.Path
	}
	if filepath.Base(e.Path) == FileName && !strings.ContainsRune(e.Path, filepath.Separator) {
		return fmt.Sprintf("no %s in %s: run skein from a fleet folder, one that holds a %s, or name one with --file", FileName, filepath.Dir(abs), FileName)
	}
	return fmt.Sprintf("%s does not exist: name a roster that does with --file, or run skein from a fleet folder", abs)
}

func (e *NoRosterError) Unwrap() error { return fs.ErrNotExist }
