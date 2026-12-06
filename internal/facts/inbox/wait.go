package inbox

// The stop's wait (#3496) is read and written here, the store of the
// agent's notes: the files it compares, and the one file that says which
// wait is the agent's now. The hook decides; this only reads and writes.

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	fwrite "github.com/birdtable/go-files/write"

	"github.com/birdtable/skein/internal/kernel/paths"
)

// Stamp is each path's size and time, one string to compare: a file that
// changed reads differently, whether or not the OS told anyone.
func Stamp(paths ...string) string {
	var s strings.Builder
	for _, p := range paths {
		if fi, err := os.Stat(p); err == nil {
			fmt.Fprintf(&s, "%s %d %d;", p, fi.Size(), fi.ModTime().UnixNano())
		} else {
			s.WriteString(p + " none;")
		}
	}
	return s.String()
}

// waitPath is the agent's wait file, beside its inbox.
func waitPath(d paths.Dirs, project, agent string) (string, error) {
	p, err := Path(d, project, agent)
	if err != nil {
		return "", err
	}
	return filepath.Join(filepath.Dir(p), "wait"), nil
}

// ClaimWait names who the agent's one wait is now.
func ClaimWait(d paths.Dirs, project, agent, who string) error {
	p, err := waitPath(d, project, agent)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	return fwrite.File(p, []byte(who), fwrite.Mode(0o600))
}

// WaitHeld is whether the agent's wait file still names who.
func WaitHeld(d paths.Dirs, project, agent, who string) bool {
	p, err := waitPath(d, project, agent)
	if err != nil {
		return false
	}
	b, err := os.ReadFile(p) //nolint:gosec // skein's own state folder
	return err == nil && string(b) == who
}
