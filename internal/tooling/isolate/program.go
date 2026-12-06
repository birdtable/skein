package isolate

import (
	"os"
	"syscall"
	"testing"
)

// WriteProgram writes body to path as a program a test runs, with mode, and
// with no fork of this process between its open and its close: a child
// forked in that window holds the write descriptor until its own exec, and
// Linux refuses an exec of the file meanwhile with ETXTBSY, "text file busy"
// (golang/go#22315, B-682, #3609). forkExec takes syscall.ForkLock to fork,
// so holding it for reading here keeps every fork out of the window; a child
// forked before the open never had the descriptor. It is the one way a test
// writes a file it then runs, so a parallel test's fork never makes it busy.
// It imports syscall for the lock, with an arch.ports.24 row, retired when
// go-testkit#90 lands (https://github.com/birdtable/go-testkit/issues/90).
func WriteProgram(t testing.TB, path string, body []byte, mode os.FileMode) {
	t.Helper()
	syscall.ForkLock.RLock()
	defer syscall.ForkLock.RUnlock()
	if err := os.WriteFile(path, body, mode); err != nil {
		t.Fatal(err)
	}
}
