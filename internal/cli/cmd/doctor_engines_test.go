package cmd

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/go-files/lock"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// engineList is a process table that lists these command lines.
type engineList struct {
	spec.Processes
	lines []spec.ProcArgs
	err   error
}

func (l engineList) Args(context.Context, string) ([]spec.ProcArgs, error) { return l.lines, l.err }

// Doctor names each skein-engine that is not the one holding this state
// folder's lock, and says where the list could not be read.
//
// What it costs when this fails: a test's Engine left running holds memory
// for hours, and nothing tells the person it is there.
func TestDoctorNamesAnEngineThatIsNotThePersonsOwn(t *testing.T) { //nolint:paralleltest // serial: it wires the process table
	d := paths.Dirs{State: isolate.TempDir(t)}
	path := filepath.Join(d.State, spec.EngineLockName)
	held, err := lock.Take(path, path+".note")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = held.Release() })
	if err := held.Note(nil); err != nil {
		t.Fatal(err)
	}
	own := spec.ProcArgs{PID: os.Getpid(), Argv: []string{"/opt/acme/skein-engine"}}
	other := spec.ProcArgs{PID: os.Getpid() + 1, Argv: []string{"/tmp/case/skein-engine"}}
	says := func(t *testing.T, l engineList) []string {
		t.Helper()
		t.Cleanup(spec.RegisterProcesses(l))
		return foreignEngines(t.Context(), d)
	}
	if w := says(t, engineList{lines: []spec.ProcArgs{own}}); len(w) != 0 {
		t.Errorf("the person's own Engine alone: %q", w)
	}
	w := says(t, engineList{lines: []spec.ProcArgs{own, other}})
	if len(w) != 1 || !strings.Contains(w[0], "/tmp/case/skein-engine") || strings.Contains(w[0], "/opt/acme") {
		t.Errorf("another Engine beside the person's own: %q", w)
	}
	w = says(t, engineList{err: errors.New("the table is closed")})
	if len(w) != 1 || !strings.Contains(w[0], "not read") {
		t.Errorf("a list that can't be read: %q", w)
	}
}
