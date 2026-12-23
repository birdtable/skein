package isolate_test

import (
	"os"
	"testing"

	"github.com/birdtable/skein/internal/tooling/isolate"
)

// The home a test sets is the one this system reads.
//
// What it costs when this fails: a test on one system reads the home of whoever runs it.
func TestHomeIsTheOneTheSystemReads(t *testing.T) {
	dir := isolate.TempDir(t)
	isolate.Home(t, dir)
	if got, err := os.UserHomeDir(); err != nil || got != dir {
		t.Errorf("the home is %q (%v), want %q", got, err, dir)
	}
}
