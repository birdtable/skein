package inbox

// The long notes' files a fleet's agents keep: listed by age, and removed
// once the Engine's sweep finds no note needs them.

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// Bodies are the long notes' files under d's state folder.
type Bodies struct{ Dirs paths.Dirs }

var _ spec.NoteBodies = Bodies{}

// Old is each long note's file of fleet's agents last written before
// before: <state>/<fleet>/agents/<agent>/notes/<id>.md.
func (b Bodies) Old(fleet string, before time.Time) ([]string, error) {
	one, err := BodyPath(b.Dirs, fleet, "x", "x")
	if err != nil {
		return nil, err
	}
	agents := filepath.Dir(filepath.Dir(filepath.Dir(one)))
	found, err := filepath.Glob(filepath.Join(agents, "*", "notes", "*.md"))
	if err != nil {
		return nil, err
	}
	var out []string
	for _, p := range found {
		fi, err := os.Lstat(p)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return out, err
		}
		if fi.Mode().IsRegular() && fi.ModTime().Before(before) {
			out = append(out, p)
		}
	}
	return out, nil
}

// Remove takes the file at path away; one already gone is no error.
func (Bodies) Remove(path string) error {
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}
