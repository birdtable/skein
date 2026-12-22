package standin

import (
	"os"
	"testing"
	"time"

	"github.com/birdtable/go-proc/proc"
)

// EndLeft ends each hold the stand-in at program left running (claude's
// "left" mode) and waits until none is listed. Call it in a Cleanup made after
// the stand-in is placed: no system removes a folder whose program still runs.
func EndLeft(t testing.TB, program string) {
	t.Helper()
	for end := time.Now().Add(10 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		held := holds(t, program)
		if len(held) == 0 {
			return
		}
		if time.Now().After(end) {
			t.Errorf("the holds %s left still run: %v", program, held)
			return
		}
		for _, pid := range held {
			_, _ = proc.EndTree(pid, 0) //nolint:errcheck // one that ended between the listing and here is ended
		}
	}
}

// holds is the pid of each process running program as a hold.
func holds(t testing.TB, program string) []int {
	t.Helper()
	all, err := proc.Cmdlines()
	if err != nil && len(all) == 0 {
		t.Errorf("the processes can't be listed, so the holds %s left are not ended: %v", program, err)
		return nil
	}
	want, err := os.Stat(program)
	if err != nil {
		return nil
	}
	var pids []int
	for _, c := range all {
		if len(c.Argv) < 2 || c.Argv[1] != holdArg {
			continue
		}
		if fi, err := os.Stat(c.Argv[0]); err == nil && os.SameFile(want, fi) {
			pids = append(pids, c.Pid)
		}
	}
	return pids
}
