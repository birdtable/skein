//go:build unix

package plan

import (
	"errors"

	"golang.org/x/sys/unix"
)

// terminate asks pid to end with SIGTERM, on which the watch ends with 0. A
// pid already gone is no error.
func terminate(pid int) error {
	if err := unix.Kill(pid, unix.SIGTERM); err != nil && !errors.Is(err, unix.ESRCH) {
		return err
	}
	return nil
}
