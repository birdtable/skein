package runlog

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/birdtable/skein/internal/tooling/isolate"
)

// Where the folder of the lines that wait is a file, or lies below one,
// whether a line waits is not known, on every system; where it is missing none
// does.
//
// What it costs when this fails: on Windows a line that waits for the forge is
// said to be none, and is never written.
func TestAFileWhereTheKeptLinesGoIsUnlisted(t *testing.T) {
	t.Parallel()
	dir := isolate.TempDir(t)
	file := filepath.Join(dir, "kept")
	if err := os.WriteFile(file, []byte("not a folder"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, at := range []string{file, filepath.Join(file, "acme")} {
		if got, err := (Kept{Dir: at}).Waiting(); !Unlisted(err) || got != nil {
			t.Errorf("%s: %v %v, want it unlisted", at, got, err)
		}
	}
	if got, err := (Kept{Dir: filepath.Join(dir, "missing")}).Waiting(); err != nil || got != nil {
		t.Errorf("a missing folder: %v %v", got, err)
	}
}
