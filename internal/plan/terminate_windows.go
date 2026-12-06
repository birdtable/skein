package plan

import (
	"errors"
	"os"
)

// terminate ends pid. Windows has no SIGTERM to hand a console process that
// is not this one's child, so the watch is ended, and the kernel lets its lock
// go as it ends; launchd's KeepAlive, which the 0 exit is for, is macOS's
// alone. A pid already gone is no error.
func terminate(pid int) error {
	p, err := os.FindProcess(pid)
	if err != nil {
		return nil //nolint:nilerr // no process has the pid: it has ended
	}
	if err := p.Kill(); err != nil && !errors.Is(err, os.ErrProcessDone) {
		return err
	}
	return nil
}
