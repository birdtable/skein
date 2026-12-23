package signalblock

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// Enter tells skein job by the report file that the block could not be set,
// and only that: a program that could not be started behind a block that was
// set leaves no report. Either is given the caller's environment and the marker
// a test skips by. Check says a step that skein can't start, before it
// asks the system.
//
// What it costs when this fails: a run whose program is missing is refused
// as if the Mac's sandbox were broken, or a broken one reads as a red test.
func TestOnlyABlockThatCouldNotBeSetIsReported(t *testing.T) {
	t.Parallel()
	none := errors.New("no block")
	for _, c := range []struct {
		name string
		err  error
		told string
	}{
		{"the block", fmt.Errorf("the dry run was refused: %w", none), "the dry run was refused: no block"},
		{"the program", errors.New("no such file"), ""},
	} {
		var got []string
		report := filepath.Join(isolate.TempDir(t), "report")
		b := Block{None: none, Run: func(_ string, _, env []string) error { got = env; return c.err }}
		err := b.Enter(report, "/bin/x", nil, []string{"A=1"})
		if !slices.Equal(got, []string{"A=1", "SKEIN_JOB_CONFINED=1"}) {
			t.Errorf("%s: the command's environment is %q, want the caller's and the marker", c.name, got)
		}
		said, rerr := os.ReadFile(report)
		if !errors.Is(err, c.err) || string(said) != c.told || (c.told == "") != errors.Is(rerr, os.ErrNotExist) {
			t.Errorf("%s: %v, reported %q (%v); want %q", c.name, err, said, rerr, c.told)
		}
	}
	asked := false
	b := Block{Step: []string{"skein", "confine"}, Can: func() error { asked = true; return none }}
	if got := b.Argv("r", "/bin/x", []string{"-a"}); !slices.Equal(got, []string{"skein", "confine", "r", "/bin/x", "-a"}) {
		t.Errorf("the step is %q", got)
	}
	if err := b.Check(); !errors.Is(err, none) || !asked {
		t.Errorf("Check: %v, the system asked: %v", err, asked)
	}
	b.StepErr, asked = os.ErrNotExist, false
	if err := b.Check(); !errors.Is(err, os.ErrNotExist) || asked {
		t.Errorf("Check with no step: %v, the system asked: %v", err, asked)
	}
}

// A host that may not give the block says so by spec.ErrNoBlockHere, so its
// jobs run unheld; where every install has it, the same answer refuses them,
// and a yes stays a yes on both.
//
// What it costs when this fails: a job on an older Linux is refused, or a job
// on a Mac whose sandbox is broken runs with no block.
func TestOnlyAnOptionalBlockMayBeMissingFromAHost(t *testing.T) {
	t.Parallel()
	no := errors.New("the kernel is old")
	for _, c := range []struct {
		optional bool
		can      error
	}{{true, no}, {false, no}, {true, nil}, {false, nil}} {
		err := Block{Optional: c.optional, Can: func() error { return c.can }}.Check()
		if (err == nil) != (c.can == nil) || !errors.Is(err, c.can) || errors.Is(err, spec.ErrNoBlockHere) != (c.optional && c.can != nil) {
			t.Errorf("optional %v, asked %v: %v", c.optional, c.can, err)
		}
	}
}
