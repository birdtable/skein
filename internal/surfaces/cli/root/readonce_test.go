package root

import (
	"testing"

	"github.com/birdtable/skein/internal/cli/cmd"
	"github.com/birdtable/skein/internal/kernel/paths"
)

// A run reads skein's folders once: the run log and the command it records
// each ask cmd.ReadDirs, and both are answered by the read the run began
// with; the run's end puts the reader back for the next (#3455).
//
// What it costs when this fails: a run reads its environment twice, and the
// run log can name a state folder the command never wrote to.
func TestARunReadsTheFoldersOnce(t *testing.T) { //nolint:paralleltest // serial: it swaps cmd.ReadDirs, the process's one reader
	was := cmd.ReadDirs
	t.Cleanup(func() { cmd.ReadDirs = was })
	reads := 0
	cmd.ReadDirs = func() (paths.Dirs, error) {
		reads++
		return paths.Dirs{State: "/x/state/skein"}, nil
	}
	restore := readOnce()
	for range 3 {
		if d, err := cmd.ReadDirs(); err != nil || d.State != "/x/state/skein" {
			t.Fatalf("the run's folders: %+v %v", d, err)
		}
	}
	restore()
	if reads != 1 {
		t.Errorf("one run read the folders %d times", reads)
	}
	if _, err := cmd.ReadDirs(); err != nil || reads != 2 {
		t.Errorf("after the run, the reader is not put back: %d reads", reads)
	}
}
