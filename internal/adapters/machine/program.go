package machine

// A running program's own file, read again: an upgrade replaces skein and
// skein-engine where they are installed, and a process keeps the program
// it started from, so the Engine and its workers would run the old build
// until something ends them. Each reads its own file as it starts, and
// again as it runs, and ends when the file there is another.

import (
	"fmt"
	"os"
	"time"
)

// A Started is a running program's file as it read it when it started.
type Started struct {
	Path string
	file os.FileInfo
}

// Running is the program at path as it is now: the one a process that
// starts from it runs.
func Running(path string) (Started, error) {
	fi, err := os.Stat(path)
	if err != nil {
		return Started{}, err
	}
	// A FileInfo may read which file it is only when first compared, from
	// its path (Windows): compared now, it is the file there at the start.
	if !os.SameFile(fi, fi) {
		return Started{}, fmt.Errorf("%s: which file it is could not be read", path)
	}
	return Started{Path: path, file: fi}, nil
}

// Changed is how the file at p's path differs from the one p started from,
// "" where it does not or can't be read: another file put in its place, as
// an install does, or the same file written since, with its time. A
// file that is not there is read as not changed: an install between its
// remove and its write is not an upgrade yet.
func (p Started) Changed() string {
	if p.file == nil {
		return ""
	}
	fi, err := os.Stat(p.Path)
	if err != nil {
		return ""
	}
	if !os.SameFile(p.file, fi) {
		return fmt.Sprintf("%s was replaced at %s", p.Path, fi.ModTime().UTC().Format(time.RFC3339))
	}
	if !fi.ModTime().Equal(p.file.ModTime()) || fi.Size() != p.file.Size() {
		return fmt.Sprintf("%s was written again at %s", p.Path, fi.ModTime().UTC().Format(time.RFC3339))
	}
	return ""
}
