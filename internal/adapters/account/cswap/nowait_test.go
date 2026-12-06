//go:build unix

package cswap

import (
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// #3547 (A-35): a switcher's file that is a pipe is refused at once, never
// waited on.
//
// What it costs when this fails: a pipe in the switcher's folder stops every
// start, whose account guard reads it.
func TestASwitchersFileThatIsAPipeIsRefusedAndNeverWaitedOn(t *testing.T) {
	t.Parallel()
	p := filepath.Join(t.TempDir(), "sequence.json")
	if err := syscall.Mkfifo(p, 0o600); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { var v any; done <- readJSON(p, &v) }()
	select {
	case err := <-done:
		if err == nil {
			t.Error("a pipe was read as the switcher's file")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the read waited on a pipe")
	}
}
