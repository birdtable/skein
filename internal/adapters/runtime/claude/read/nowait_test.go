package read

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/birdtable/go-files/filestest"
)

// A record that is a pipe is refused at once, never waited on.
//
// What it costs when this fails: one pipe in Claude's sessions folder stops
// status, the plan and the view, which read every record there.
func TestARecordThatIsAPipeIsRefusedAndNeverWaitedOn(t *testing.T) {
	t.Parallel()
	p := filepath.Join(t.TempDir(), "4101.json")
	filestest.Pipe(t, p, os.FileMode(0o600))
	done := make(chan error, 1)
	go func() { _, err := readCapped(p, 1<<20); done <- err }()
	select {
	case err := <-done:
		if err == nil {
			t.Error("a pipe was read as a record")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the read waited on a pipe")
	}
}
