package proc

import gp "github.com/birdtable/go-proc/proc"

// Footprint is pid's memory by the figure each system sums (D20), as
// go-proc reads it: the physical footprint on macOS, PSS on Linux, the
// private working set on Windows. A process skein may not inspect, such as
// one of root's, is an error: unread, never 0.
func Footprint(pid int) (int64, error) {
	b, _, err := gp.Footprint(pid)
	return b, err
}
