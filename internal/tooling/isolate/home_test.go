package isolate_test

import (
	"os"
	"testing"

	"github.com/birdtable/skein/internal/tooling/isolate"
)

// The home a test sets is the one this system reads.
//
// What it costs when this fails: a test on one system reads the home of whoever runs it.
func TestHomeIsTheOneTheSystemReads(t *testing.T) { //nolint:paralleltest // serial: Home sets the process's own
	dir := isolate.TempDir(t)
	isolate.Home(t, dir)
	if got, err := os.UserHomeDir(); err != nil || got != dir { //nolint:forbidigo // what the system reads is what is asked
		t.Errorf("the home is %q (%v), want %q", got, err, dir)
	}
}
