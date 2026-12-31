package rostertree

// The roster's file read from where it is, with the machine's clones and launcher.

import (
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"strings"

	domainroster "github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// LoadRoster reads and checks the roster file at path, with machine.toml's
// [clones] and launcher from d's config folder. A file it cannot read is an
// error naming the file and the line, never the defaults.
func LoadRoster(d paths.Dirs, path string) (*domainroster.Formation, error) {
	f, _, err := LoadRosterSource(d, path)
	return f, err
}

// LoadRosterSource is LoadRoster with the bytes the roster was read from, for a
// caller that writes a file of its own from them.
func LoadRosterSource(d paths.Dirs, path string) (*domainroster.Formation, []byte, error) {
	files, err := oneLoad()
	if err != nil {
		return nil, nil, err
	}
	return loadRoster(files, d, path)
}

// loadRoster is LoadRosterSource through files, the reader of the load it
// is part of.
func loadRoster(files spec.ConfigFiles, d paths.Dirs, path string) (*domainroster.Formation, []byte, error) {
	b, err := files.Read(path, MaxFile)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil, &NoRosterError{Path: path}
	}
	if big := (*spec.TooBig)(nil); errors.As(err, &big) {
		big.Path = filepath.Base(path) // named as the config tree names it
	}
	if err != nil {
		return nil, nil, err
	}
	f, err := parseRoster(files, path, b)
	if err != nil {
		return f, nil, err
	}
	takeMachine(files, f, d)
	return f, b, nil
}

// takeMachine puts machine.toml's [clones] and its launcher, from d's config
// folder, on f, and neither where it can't be read: rostertree.Load is what says a
// machine.toml does not read.
func takeMachine(files spec.ConfigFiles, f *domainroster.Formation, d paths.Dirs) {
	if d.Config == "" {
		return
	}
	c, err := readMachine(files, filepath.Join(d.Config, "machine.toml"))
	if err != nil {
		return
	}
	f.Clones = c.Clones
	f.TakeLauncher(c.MachineLauncher())
}

// A NoRosterError is a roster file that is not there.
type NoRosterError struct{ Path string }

func (e *NoRosterError) Error() string {
	abs, err := filepath.Abs(e.Path)
	if err != nil {
		abs = e.Path
	}
	if filepath.Base(e.Path) == domainroster.FileName && !strings.ContainsRune(e.Path, filepath.Separator) {
		return fmt.Sprintf("no %s in %s: run skein from a fleet folder, one that holds a %s, or name one with --file", domainroster.FileName, filepath.Dir(abs), domainroster.FileName)
	}
	return fmt.Sprintf("%s does not exist: name a roster that does with --file, or run skein from a fleet folder", abs)
}

func (e *NoRosterError) Unwrap() error { return fs.ErrNotExist }
