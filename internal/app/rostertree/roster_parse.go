package rostertree

// The roster's bytes made a Doc by kernel/tomllines and a Formation by
// domain/roster, with the files beside it read through the wired config
// files.

import (
	"fmt"

	domainroster "github.com/birdtable/skein/internal/domain/roster" // a test of this package names a const roster
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/tomllines"
)

// ParseRoster reads and checks a roster held in memory. path is only for the
// errors, and the folder its kinds/ and agents/ files are read from.
func ParseRoster(path string, b []byte) (*domainroster.Formation, error) {
	files, err := oneLoad()
	if err != nil {
		files = nil // no reader wired reads nothing, as an unreadable file; rostertree.Load refuses it
	}
	return parseRoster(files, path, b)
}

// oneLoad is the wired reader for one load (spec.ConfigFiles.ForOneLoad).
func oneLoad() (spec.ConfigFiles, error) {
	files, err := spec.WiredConfigFiles()
	if err != nil {
		return nil, err
	}
	return files.ForOneLoad(), nil
}

// parseRoster is ParseRoster, the files beside the roster read through
// files, the reader of the load it is part of; nil reads none.
func parseRoster(files spec.ConfigFiles, path string, b []byte) (*domainroster.Formation, error) {
	doc, err := tomllines.Doc(path, "project", b)
	if err != nil {
		// A [launcher] table beside the roster's own launcher = "tmux" is a key
		// set twice, which names nothing the person can do about it.
		if at, ok := tomllines.LinesOf(b).Headers["launcher"]; ok {
			return nil, fmt.Errorf("%s:%d: %s", path, at, domainroster.LauncherIsTheMachines())
		}
		return nil, err
	}
	return domainroster.Build(doc, b, beside{files})
}

// beside is domainroster.Beside on one load's config files, nil where no
// reader is wired.
type beside struct{ files spec.ConfigFiles }

var _ domainroster.Beside = beside{}

// File is the TOML file at path, a Doc with no keys where it can't be read.
func (r beside) File(path string) spec.Doc {
	if r.files == nil {
		return spec.Doc{Path: path}
	}
	b, err := r.files.Read(path, MaxFile)
	if err != nil {
		return spec.Doc{Path: path}
	}
	doc, err := tomllines.Doc(path, "", b)
	if err != nil {
		return spec.Doc{Path: path}
	}
	return doc
}

// List is the names of the files in dir, none where it can't be read.
func (r beside) List(dir string) []string {
	if r.files == nil {
		return nil
	}
	names, err := r.files.List(dir)
	if err != nil {
		return nil
	}
	return names
}
