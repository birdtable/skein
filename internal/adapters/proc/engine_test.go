package proc

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/tooling/isolate"
)

// endsAtOnce names, in a child's environment, this test binary run as an
// Engine that ends as it starts (TestMain).
const endsAtOnce = "PROC_TEST_ENDS_AT_ONCE"

// A started Engine's end is told once its process has ended, and its pid is
// the process's own.
//
// What it costs when this fails: a command waits its whole 30 s on an Engine
// that ended at once.
func TestAStartedEnginesEndIsTold(t *testing.T) {
	t.Parallel()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	ran, err := StartEngine(exe, filepath.Join(isolate.TempDir(t), "engine", "out.log"), append(testkit.Clean(os.Environ()), endsAtOnce+"=1"))
	if err != nil {
		t.Fatal(err)
	}
	if ran.PID <= 0 || ran.PID == os.Getpid() {
		t.Errorf("its pid is %d", ran.PID)
	}
	select {
	case <-ran.Ended:
	case <-time.After(time.Minute): // a hang, not a limit
		t.Fatal("its end was not told")
	}
}
