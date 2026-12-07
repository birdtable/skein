package spool

import (
	"errors"
	"io/fs"
	"os"

	"github.com/birdtable/skein/internal/kernel/paths"
)

// DatabaseThere is whether the machine's database under d is there, so it
// may hold calls the spool's lines do not; a path that cannot be read is
// taken as there, and skein-engine asked.
func DatabaseThere(d paths.Dirs) bool {
	p, err := d.MachineDatabase()
	if err != nil {
		return true
	}
	_, err = os.Stat(p)
	return !errors.Is(err, fs.ErrNotExist)
}
