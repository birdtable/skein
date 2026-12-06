package claude

import (
	"path/filepath"

	"github.com/birdtable/go-files/nowait"
)

// readNoWait is path's bytes, no more than limit (#3547, A-35): links are
// followed as the system follows them, so a dotfile-managed .claude.json or
// settings.json reads, but a pipe, or anything else that is not a regular
// file, is refused at once, never waited on, and a file past limit is refused
// whole, matching nowait.ErrOverCap.
func readNoWait(path string, limit int64) ([]byte, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	return nowait.Read(abs, limit)
}
