package proc

import (
	"os"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec/contract"
)

// This machine's process table keeps the Processes slot's promises, with
// this test's own process as the live pid and one no system hands out as
// the dead one (#872).
//
// What it costs when this fails: a pid a crashed agent left, or one another
// process took since, reads as its session still running.
func TestTheProcessTableKeepsTheProcessesContract(t *testing.T) {
	contract.Processes(t, func(t *testing.T) contract.ProcessesCase {
		start, err := StartOf(os.Getpid())
		if err != nil || start == "" {
			t.Fatalf("could not read this process's start: %q, %v", start, err)
		}
		return contract.ProcessesCase{Processes: Reader{}, Live: os.Getpid(), LiveStart: start, Dead: 99_999_999}
	})
}
