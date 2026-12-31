package databaseclient

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/go-files/lock"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// ending is a start of a program that ends at once, saying line.
func ending(starts *int, line string) func() (spec.EngineStarted, error) {
	return func() (spec.EngineStarted, error) {
		*starts++
		over := make(chan struct{})
		close(over)
		return spec.EngineStarted{PID: 7, Ended: over, Said: func() (string, string) { return line, "its log" }}, nil
	}
}

// A program that ends each time it is started is not started for ever: Up
// says why, in the program's own words.
//
// What it costs when this fails: a person waits two minutes and reads "no
// answer" where the program had said what is wrong.
func TestAProgramThatWillNotStartIsSaidInItsOwnWords(t *testing.T) {
	t.Parallel()
	starts := 0
	_, err := Starter{State: isolate.TempDir(t), Start: ending(&starts, "no room on the disk")}.Up(t.Context())
	if err == nil || !strings.Contains(err.Error(), "no room on the disk") || !strings.Contains(err.Error(), "its log") {
		t.Errorf("it says %v, want the program's own words and where they are", err)
	}
	if starts != tries {
		t.Errorf("it was started %d times, want %d", starts, tries)
	}
}

// holds takes the lock under state as a skein-database at step would.
func holds(t *testing.T, state string, note spec.DatabaseHold) *lock.Lock {
	t.Helper()
	path := filepath.Join(state, spec.DatabaseLockName)
	l, err := lock.Take(path, path+".note")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Release() }) // released already, where the test did
	if err := l.Note(note); err != nil {
		t.Fatal(err)
	}
	return l
}

// Neither a start nor an end is an agent's command's to ask, whether nothing
// runs or what runs hangs.
//
// What it costs when this fails: an agent holds, or ends, the one process
// every fleet's databases are in.
func TestAnAgentsCommandNeitherStartsNorEndsIt(t *testing.T) {
	t.Parallel()
	never := Starter{
		State: isolate.TempDir(t), Agent: "builder-2", HungAfter: time.Millisecond,
		Start: func() (spec.EngineStarted, error) { t.Error("it was started"); return spec.EngineStarted{}, nil },
		End:   func(int, string) error { t.Error("it was ended"); return nil },
	}
	if _, err := never.Up(t.Context()); !errors.Is(err, ErrAgent) {
		t.Errorf("with none running: %v, want an agent's refusal", err)
	}
	holds(t, never.State, spec.DatabaseHold{Start: "then", Step: "starting"})
	if _, err := never.Up(t.Context()); err == nil || !strings.Contains(err.Error(), "never ends it") {
		t.Errorf("with a hung one: %v, want an agent's refusal", err)
	}
}

// A holder whose step moves is progressing, and is not ended; one that stands
// still is ended by the pid and the start its own note names, once.
//
// What it costs when this fails: a slow close is killed halfway through a
// database, or a hung process keeps every fleet from its rows for good.
func TestOnlyAHolderThatStandsStillIsEnded(t *testing.T) {
	t.Parallel()
	const hung = time.Hour
	ends := 0
	s := Starter{
		State: isolate.TempDir(t), HungAfter: hung,
		Start: func() (spec.EngineStarted, error) {
			t.Error("one was started beside it")
			return spec.EngineStarted{}, nil
		},
		End: func(pid int, start string) error {
			ends++
			if pid != os.Getpid() || start != "then" {
				t.Errorf("it ended process %d started %q, not the lock's", pid, start)
			}
			return nil
		},
	}
	l := holds(t, s.State, spec.DatabaseHold{Start: "then", Step: "0"})
	var a attempt
	after := func(d time.Duration, want int, what string) {
		t.Helper()
		a.passed(d)
		if err := s.step(&a); err != nil {
			t.Fatal(err)
		}
		if ends != want {
			t.Errorf("%s, it was ended %d times, want %d", what, ends, want)
		}
	}
	after(hung, 0, "first seen")
	for i := range 3 { // past HungAfter in all
		if err := l.Note(spec.DatabaseHold{Start: "then", Step: strings.Repeat("i", i+1)}); err != nil {
			t.Fatal(err)
		}
		after(hung, 0, "with a new step")
	}
	after(hung-1, 0, "still for less than the limit")
	after(1, 1, "still for the limit")
	after(hung-1, 1, "given the limit again to go")
}

// A socket record that names no path is said, not waited on: asking again
// won't mend it.
//
// What it costs when this fails: a file another program damaged reads as
// "not running" for two minutes.
func TestARecordThatNamesNoSocketIsSaid(t *testing.T) {
	t.Parallel()
	state := isolate.TempDir(t)
	dir := filepath.Join(state, spec.DatabaseSocketFolder)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, spec.DatabaseSocketRecord), []byte("nowhere\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := At(state).Health(t.Context()); err == nil || errors.Is(err, ErrNoAnswer) || !strings.Contains(err.Error(), "nowhere") {
		t.Errorf("it says %v, want what the record holds", err)
	}
}
