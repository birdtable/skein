package machine

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/birdtable/go-files/lock"

	"github.com/birdtable/skein/internal/tooling/isolate"
)

// lockShutsOthersOut is whether a lock on a file here refuses another
// handle's write to it, asked of a file of the probe's own: a lock that
// only advises (Linux, macOS) lets the write through.
func lockShutsOthersOut(t *testing.T) bool {
	t.Helper()
	p := filepath.Join(isolate.TempDir(t), "probe")
	l, err := lock.Take(p, "")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Release() }()
	return os.WriteFile(p, []byte("x"), 0o600) != nil
}
