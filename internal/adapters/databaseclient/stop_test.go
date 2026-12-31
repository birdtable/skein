package databaseclient

import (
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// A stop ends the process the lock's note names, by its pid and its start,
// and answers it once the lock is free; with none running it ends nothing.
//
// What it costs when this fails: skein engine stop leaves skein-database
// running, or ends a process that is not it.
func TestAStopEndsTheOneTheLockNames(t *testing.T) {
	t.Parallel()
	state := isolate.TempDir(t)
	never := func(int, string) error { t.Error("it ended one where none ran"); return nil }
	if pid, err := Stop(t.Context(), state, never); pid != 0 || err != nil {
		t.Errorf("with none running: process %d, %v", pid, err)
	}
	l := holds(t, state, spec.DatabaseHold{Start: "then", Step: "serving"})
	if pid, held, err := Held(state); pid != os.Getpid() || !held || err != nil {
		t.Errorf("the holder reads as process %d, held %t, %v", pid, held, err)
	}
	pid, err := Stop(t.Context(), state, func(pid int, start string) error {
		if pid != os.Getpid() || start != "then" {
			t.Errorf("it ended process %d started %q, not the lock's", pid, start)
		}
		return l.Release()
	})
	if pid != os.Getpid() || err != nil {
		t.Errorf("the stop answered process %d, %v", pid, err)
	}
}

// A stop that can't end it says so, and one whose lock stays held gives up.
//
// What it costs when this fails: a person reads that skein-database stopped
// while it runs, or the command never ends.
func TestAStopThatDoesNotEndItSaysSo(t *testing.T) {
	t.Parallel()
	state := isolate.TempDir(t)
	holds(t, state, spec.DatabaseHold{Start: "then", Step: "serving"})
	no := errors.New("it still runs")
	if _, err := Stop(t.Context(), state, func(int, string) error { return no }); !errors.Is(err, no) {
		t.Errorf("an end that failed: %v", err)
	}
	ends := 0
	_, err := Stop(t.Context(), state, func(int, string) error { ends++; return nil })
	if err == nil || !strings.Contains(err.Error(), "held again") || ends != tries {
		t.Errorf("a lock that stays held: %v after %d ends", err, ends)
	}
}
