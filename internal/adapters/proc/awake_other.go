//go:build !darwin

package proc

import (
	"io/fs"
	"os"

	gp "github.com/birdtable/go-proc/proc"

	"github.com/birdtable/skein/internal/kernel/paths"
)

// HoldAwake keeps the machine from idle sleep while the process pid runs,
// through systemd-inhibit where the machine has it, as a Linux with logind
// does, and says what it did: AwakeHeld, AwakeKept, or why it is unheld
// (holdAwake). A machine without it is unheld and sleeps as it would. The
// hold's log goes in d's state folder, the folders the hook read at its start.
func HoldAwake(d paths.Dirs, pid int) string {
	return holdAwake(pid, inhibitor{lookPath: func(string) (string, error) { return installed(inhibitPath) }, running: inhibitRunning, start: func(args []string) (started, error) {
		if d.State == "" {
			return started{}, paths.ErrNoState
		}
		return inhibitStart(d.State, args)
	}})
}

// inhibitRunning is whether a hold with args is already there: a resume, a
// /clear or a compaction adds none. No pgrep reads as none there; one that
// is there and fails is an error (holdLook).
func inhibitRunning(args []string) (bool, error) {
	if _, err := installed(pgrepPath); err != nil {
		return false, nil //nolint:nilerr // a machine with no pgrep has no way to look, ever
	}
	return holdLook(gp.Run, args)
}

// installed is path when a file is there to run: a lookup only, which
// runs nothing.
func installed(path string) (string, error) {
	fi, err := os.Stat(path)
	if err != nil {
		return "", err
	}
	if !fi.Mode().IsRegular() {
		return "", fs.ErrNotExist
	}
	return path, nil
}

// inhibitPath is where systemd's distributions ship systemd-inhibit; /bin
// is the same folder on every distribution that merged /usr.
const inhibitPath = "/usr/bin/" + inhibit
