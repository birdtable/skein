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

// engineList is a process table that lists these command lines, each by its
// program's name.
type engineList struct {
	spec.Processes
	lines []spec.ProcArgs
	err   error
}

func (l engineList) Args(_ context.Context, program string) ([]spec.ProcArgs, error) {
	var of []spec.ProcArgs
	for _, r := range l.lines {
		if filepath.Base(r.Argv[0]) == program {
			of = append(of, r)
		}
	}
	return of, l.err
}

// Doctor names each skein-engine and skein-database that is not the one
// holding its lock in this state folder, and says where the list could not be
// read.
//
// What it costs when this fails: a program a test left running holds memory
// for hours, and nothing tells the person it is there.
func TestDoctorNamesAProgramThatIsNotThePersonsOwn(t *testing.T) { //nolint:paralleltest // serial: it wires the process table
	for program, name := range map[string]string{spec.EngineProgram: spec.EngineLockName, spec.DatabaseProgram: spec.DatabaseLockName} { //nolint:paralleltest // serial, as the test: each case wires the process table
		t.Run(program, func(t *testing.T) { namesAnother(t, program, name) })
	}
}

// namesAnother is the test for one program, whose lock is called name.
func namesAnother(t *testing.T, program, name string) {
	t.Helper()
	d := paths.Dirs{State: isolate.TempDir(t)}
	path := filepath.Join(d.State, name)
	held, err := lock.Take(path, path+".note")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = held.Release() })
	if err := held.Note(nil); err != nil {
		t.Fatal(err)
	}
	own := spec.ProcArgs{PID: os.Getpid(), Argv: []string{"/box/acme/" + program}}
	other := spec.ProcArgs{PID: os.Getpid() + 1, Argv: []string{"/box/case/" + program}}
	says := func(t *testing.T, l engineList) []string {
		t.Helper()
		t.Cleanup(spec.RegisterProcesses(l))
		return foreignPrograms(t.Context(), d)
	}
	if w := says(t, engineList{lines: []spec.ProcArgs{own}}); len(w) != 0 {
		t.Errorf("the person's own alone: %q", w)
	}
	w := says(t, engineList{lines: []spec.ProcArgs{own, other}})
	if len(w) != 1 || !strings.Contains(w[0], "/box/case/"+program) || strings.Contains(w[0], "/box/acme") {
		t.Errorf("another beside the person's own: %q", w)
	}
	w = says(t, engineList{err: errors.New("the table is closed")})
	if len(w) != 2 || !strings.Contains(w[0], "not read") || !strings.Contains(w[1], "not read") { // a line for each program
		t.Errorf("a list that can't be read: %q", w)
	}
}
