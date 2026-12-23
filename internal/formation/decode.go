package formation

// The roster's bytes made a Doc by kernel/tomllines and a Formation by
// domain/roster, with the files beside it read through the wired config
// files.

import (
	"fmt"

	domainroster "github.com/birdtable/skein/internal/domain/roster" // a test of this package names a const roster
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/tomllines"
)

// Parse reads and checks a formation held in memory. path is only for the
// errors, and the folder its kinds/ and agents/ files are read from.
func Parse(path string, b []byte) (*Formation, error) {
	doc, err := tomllines.Doc(path, "project", b)
	if err != nil {
		// A [launcher] table beside the roster's own launcher = "tmux" is a key
		// set twice, which names nothing the person can do about it.
		if at, ok := tomllines.LinesOf(b).Headers["launcher"]; ok {
			return nil, fmt.Errorf("%s:%d: %s", path, at, domainroster.LauncherIsTheMachines())
		}
		return nil, err
	}
	return domainroster.Build(doc, b, beside{})
}

// beside is domainroster.Beside on the wired config files.
type beside struct{}

var _ domainroster.Beside = beside{}

// File is the TOML file at path, a Doc with no keys where it can't be read.
func (beside) File(path string) spec.Doc {
	files, err := spec.WiredConfigFiles()
	if err != nil {
		return spec.Doc{Path: path} // no reader wired reads nothing, as an unreadable file; rostertree.Load refuses it
	}
	b, err := files.Read(path, maxFile)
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
func (beside) List(dir string) []string {
	files, err := spec.WiredConfigFiles()
	if err != nil {
		return nil // no reader wired reads nothing, as an unreadable folder; rostertree.Load refuses it
	}
	names, err := files.List(dir)
	if err != nil {
		return nil
	}
	return names
}

// KeyLines is tomllines.KeyLines.
func KeyLines(src []byte) map[string]int { return tomllines.KeyLines(src) }

// TableLines is tomllines.TableLines.
func TableLines(src []byte) map[string]int { return tomllines.TableLines(src) }
