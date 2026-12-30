package cswap

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/birdtable/go-files/filestest"
)

// A switcher's file that is a pipe is refused at once, never
// waited on.
//
// What it costs when this fails: a pipe in the switcher's folder stops every
// start, whose account guard reads it.
func TestASwitchersFileThatIsAPipeIsRefusedAndNeverWaitedOn(t *testing.T) {
	t.Parallel()
	p := filepath.Join(t.TempDir(), "sequence.json")
	filestest.Pipe(t, p, os.FileMode(0o600))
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
