package ui

// The claims this package makes about its own output. Each one was a comment
// first; a test is the only form of them that fails when the code drifts.

import (
	"io"
	"os"
	"strings"
	"testing"

	look "github.com/birdtable/go-console/ui"
)

// capture swaps a stream for a pipe and returns what was written to it.
func capture(t *testing.T, which **os.File, f func()) string {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatalf("pipe: %v", err)
	}
	saved := *which
	*which = w
	done := make(chan string, 1)
	go func() {
		b, _ := io.ReadAll(r)
		done <- string(b)
	}()
	f()
	*which = saved
	_ = w.Close()
	out := <-done
	_ = r.Close()
	return out
}

// on makes this package print through a session on term for t: its own test
// session, the one UseSession would be handed.
func on(t *testing.T, term look.Terminal, opts ...look.SessionOption) {
	t.Helper()
	was := session.Load()
	t.Cleanup(func() { session.Store(was) })
	UseSession(look.New(append([]look.SessionOption{look.On(term)}, opts...)...))
}

// plainStreams pins both streams to "no terminal", which is what a scheduled
// run sees and what makes output assertions comparable.
func plainStreams(t *testing.T) {
	t.Helper()
	on(t, look.Terminal{})
}

// Warn and Die paint against stderr's own detection: a stderr that takes no
// colour is written no escapes, whatever stdout takes, and one that does is
// painted (#3460: go-console paints stdout's way, so the label is painted
// only where both take colour).
func TestAWarningIsPaintedAgainstStderrNotStdout(t *testing.T) {
	var file strings.Builder
	on(t, look.Terminal{Colour: true}, look.Err(&file)) // stdout a terminal, stderr a file
	if Warn("a.jpg moved while it was being read"); strings.Contains(file.String(), "\x1b") {
		t.Errorf("stderr took no colour and the warning was painted: %q", file.String())
	}
	on(t, look.Terminal{Colour: true, ErrColour: true}) // stderr a terminal

	got := capture(t, &os.Stderr, func() { Warn("a.jpg moved while it was being read") })
	if !strings.Contains(got, "\x1b") {
		t.Errorf("stderr was a terminal and the warning was not painted: %q", got)
	}
}

// Die and Needed are different news and must not look alike: one is a fault,
// one is a setup step the reader has not reached.
func TestAMissingPrerequisiteDoesNotReadAsAFault(t *testing.T) {
	plainStreams(t)
	needed := capture(t, &os.Stderr, func() { _ = Needed("exiftool is not installed yet") })
	died := capture(t, &os.Stderr, func() { _ = Die("exiftool is not installed yet") })

	if strings.HasPrefix(needed, "error:") {
		t.Errorf("a missing prerequisite was labelled as an error: %q", needed)
	}
	if !strings.HasPrefix(died, "error:") {
		t.Errorf("a failure was not labelled as an error: %q", died)
	}
	if needed == died {
		t.Error("a prerequisite and a failure printed identically")
	}
}

// Both are a hard stop. A missing external tool that exits 0 is the fail-green
// R7 exists for: without exiftool every photograph compares as new.
func TestBothRefusalsExitNonZero(t *testing.T) {
	plainStreams(t)
	capture(t, &os.Stderr, func() {
		if got := Needed("x"); got == 0 {
			t.Error("a missing prerequisite exited 0")
		}
		if got := Die("x"); got == 0 {
			t.Error("a failure exited 0")
		}
	})
}
