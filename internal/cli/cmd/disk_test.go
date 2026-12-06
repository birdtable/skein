package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/paths"
)

// What it costs when this fails: the disk fills and status and the report
// do not say which agent holds it (#3481).
func TestDiskLinesNameFreeSpaceAndEachAgentsLargest(t *testing.T) {
	t.Parallel()
	state := t.TempDir()
	at := filepath.Join(state, "acme", "agents", "builder", "tmp", "t.log")
	if err := os.MkdirAll(filepath.Dir(at), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(at, []byte("log"), 0o600); err != nil {
		t.Fatal(err)
	}
	got := strings.Join(diskLines(paths.Dirs{State: state}, "acme"), "\n")
	for _, want := range []string{"free: ", "scratch and tmp, acme: ", "builder: ", "(tmp/t.log "} {
		if !strings.Contains(got, want) {
			t.Errorf("no %q in:\n%s", want, got)
		}
	}
}
