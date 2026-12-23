package proc

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// What a started Engine said is this run's own line: its last in the day
// log, without the time and the name, or what a crash says of itself, never
// an earlier run's and never a line of a crash's stacks.
//
// What it costs when this fails: a person reads only that a process ended,
// or a reason that was yesterday's.
func TestWhatAStartedEngineSaidIsThisRunsOwnLine(t *testing.T) {
	t.Parallel()
	const old, stamp = "2026-12-22T10:00:00Z skein-engine: yesterday's reason\n", "2026-12-23T10:00:00Z skein-engine: "
	for _, c := range []struct {
		name, day, panics string // what this run adds to each file
		anew              bool   // the day log was started anew since
		line, file        string
	}{
		{name: "nothing"},
		{name: "a refusal", day: stamp + "one\n" + stamp + "the socket's path is too long: choose a shorter one\n\n", line: "the socket's path is too long: choose a shorter one", file: spec.EngineLogFile},
		{name: "a refusal after midnight", day: stamp + "no\n", anew: true, line: "no", file: spec.EngineLogFile},
		{name: "a crash", day: stamp + "listening\n", panics: "\npanic: a nil map\n\ngoroutine 1 [running]:\nmain.main()\n", line: "panic: a nil map", file: spec.EnginePanicFile},
		{name: "a program that can't run", panics: "a library is missing\n", line: "a library is missing", file: spec.EnginePanicFile},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			dir := isolate.TempDir(t)
			day, panics := filepath.Join(dir, spec.EngineLogFile), filepath.Join(dir, spec.EnginePanicFile)
			put(t, day, old)
			put(t, panics, "panic: yesterday's crash\n")
			said := engineSaid(panics)
			if c.anew {
				if err := os.Truncate(day, 0); err != nil {
					t.Fatal(err)
				}
			}
			put(t, day, c.day)
			put(t, panics, c.panics)
			line, file := said()
			if file != "" {
				file = filepath.Base(file)
			}
			if line != c.line || file != c.file {
				t.Errorf("said %q in %q, want %q in %q", line, file, c.line, c.file)
			}
		})
	}
}

// put adds text to the file at path.
func put(t *testing.T, path, text string) {
	t.Helper()
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600) //nolint:gosec // the test's own file
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString(text); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
}
