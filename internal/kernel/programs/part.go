package programs

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/birdtable/go-proc/proc"
)

// Part is one program of a release, in the shape of go-nameplate's Part, for
// a release that is one plain folder.
//
// TODO(birdtable/go-nameplate v0.1.0): `type Part = nameplate.Part`, and the
// rest of this file goes.
type Part struct {
	// Name is the name as it is typed, and the file's in a plain folder.
	Name string
	// Title is the name as a person is shown it.
	Title string
	// Identifier is the part's own, which never changes once released.
	Identifier string
}

// Beside is p's file in the release that path is a program of, path's links
// followed. A part that is not there matches fs.ErrNotExist.
func (p Part) Beside(path string) (string, error) {
	followed, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", fmt.Errorf("the program %s: %w", p.Name, err)
	}
	file := filepath.Join(filepath.Dir(followed), proc.LocalFileName(p.Name))
	if _, err := os.Stat(file); err != nil {
		return "", fmt.Errorf("the program %s: %w", p.Name, err)
	}
	return file, nil
}

// Typed is the file with p's typed name in the release that path is a
// program of. One that is not there matches fs.ErrNotExist.
func (p Part) Typed(path string) (string, error) { return p.Beside(path) }

// Named is whether name, a path or a command line's first word, ends in
// either of p's names.
func (p Part) Named(name string) bool {
	base := proc.LocalProgramName(name)
	return strings.EqualFold(base, p.Name) || strings.EqualFold(base, p.Title)
}
