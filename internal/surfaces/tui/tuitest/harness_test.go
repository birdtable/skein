package tuitest

import (
	"bufio"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/surfaces/tui"
	"github.com/birdtable/skein/internal/surfaces/tui/widgets"
	"github.com/birdtable/skein/internal/tooling/readtest"
	"github.com/birdtable/skein/internal/view/read"
)

// newRoot is the terminal app's root screen, which reads nothing.
func newRoot(read.Config) Screen { return tui.New(widgets.Look{Plain: true}) }

// The root screen at 80 by 24 against its golden, and at 120 by 40 and 200 by 50
// the same rows, inside the size, with its borders in line.
//
// What it costs when this fails: a screen's change reaches a reader unseen, or a
// wide terminal draws it broken.
func TestHarnessGolden(t *testing.T) { //nolint:paralleltest // serial: readtest.Config sets XDG_STATE_HOME
	cfg := readtest.Config(t)
	Check(t, "root", cfg, newRoot)
	if res := Draw(cfg, newRoot, 80, 24, "q"); !res.Quit {
		t.Errorf("q did not quit the root screen:\n%s", res.Frame)
	}
}

// Faults names each thing a frame breaks, and none in a sound one.
//
// What it costs when this fails: a frame past the terminal's edge or with a torn
// border passes the wide sizes' check.
func TestFaultsFire(t *testing.T) {
	t.Parallel()
	sound := "a │ b\nc │ d"
	if f := Faults(sound, 5, 2); len(f) != 0 {
		t.Errorf("a sound frame has faults: %q", f)
	}
	for frame, want := range map[string]string{
		"a │ b\nc │ d\ne": "3 rows",
		"a │ b\ncc │ d":   "first border at column 3, not 2",
		"a │ b\nc │ d �":  "did not decode",
		"abcdef\nc":       "6 cells wide",
	} {
		if f := strings.Join(Faults(frame, 5, 2), "; "); !strings.Contains(f, want) {
			t.Errorf("Faults(%q) is %q, want one naming %q", frame, f, want)
		}
	}
}

// No gate passes -update: a golden is written only by a person who reads the diff.
//
// What it costs when this fails: a check run rewrites the goldens and passes
// whatever a screen draws.
func TestNoGateWritesAGolden(t *testing.T) {
	t.Parallel()
	top := filepath.Join("..", "..", "..", "..")
	files := []string{filepath.Join(top, "Makefile"), filepath.Join(top, "Taskfile.yml")}
	for _, dir := range []string{"scripts", "hooks", "gate"} {
		more, _ := filepath.Glob(filepath.Join(top, dir, "*"))
		files = append(files, more...)
	}
	for _, f := range files {
		fh, err := os.Open(f)
		if err != nil {
			continue
		}
		sc := bufio.NewScanner(fh)
		for n := 1; sc.Scan(); n++ {
			if strings.Contains(sc.Text(), " -update") {
				t.Errorf("%s:%d passes -update: %s", f, n, sc.Text())
			}
		}
		_ = fh.Close()
	}
}
