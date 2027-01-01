package proc

import (
	"errors"
	"os"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// SessionEnded is whether the session whose process is pid has ended, for a
// hook that waits under it: that process is gone, or its pid is another's by
// its start time. The hook's own parent does not say it, being the small hook
// program where that ran skein, and on Windows a parent's pid never changes.
// The parent is what is watched only where the runtime named no pid or its
// start can't be read. A read that fails later is not an end.
func SessionEnded(pid int) func() bool {
	if pid > 0 {
		start, err := Start(pid)
		if err == nil {
			return func() bool { return Alive(pid, start) == spec.No }
		}
		if errors.Is(err, ErrGone) {
			return func() bool { return true }
		}
	}
	parent := os.Getppid()
	return func() bool { return os.Getppid() != parent }
}
