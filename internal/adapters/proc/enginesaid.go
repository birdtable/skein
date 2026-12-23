package proc

import (
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/birdtable/skein/internal/kernel/redact"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// saidMost bounds what is read of one file a started Engine wrote to.
const saidMost = 1 << 20

// engineSaid is EngineStarted's Said for an Engine about to start with its
// output added to panics, whose day log is beside it. The Engine's own words
// go to the day log, and only a crash, or a program the system could not run,
// writes to panics itself, so that file is read first. Both hold earlier
// runs' lines, so each is read from where it ends now; one that is shorter by
// then was started anew, and is read whole.
func engineSaid(panics string) func() (line, file string) {
	day := filepath.Join(filepath.Dir(panics), spec.EngineLogFile)
	panicsFrom, dayFrom := sizeOf(panics), sizeOf(day)
	return func() (string, string) {
		if l := crashLine(linesFrom(panics, panicsFrom)); l != "" {
			return l, panics
		}
		lines := linesFrom(day, dayFrom)
		if len(lines) == 0 {
			return "", ""
		}
		last := lines[len(lines)-1]
		if _, said, ok := strings.Cut(last, spec.EngineProgram+": "); ok { // after its time and its name
			last = said
		}
		return last, day
	}
}

// crashLine is the line of a crash that says what it was, which its stacks
// follow, else the last of lines, "" for none.
func crashLine(lines []string) string {
	for _, l := range lines {
		if strings.HasPrefix(l, "panic: ") || strings.HasPrefix(l, "fatal error: ") {
			return l
		}
	}
	if len(lines) == 0 {
		return ""
	}
	return lines[len(lines)-1]
}

func sizeOf(path string) int64 {
	info, err := os.Stat(path)
	if err != nil {
		return 0
	}
	return info.Size()
}

// linesFrom is the lines that are not blank after from in the file at path,
// redacted; none where it can't be read, since where to look is said anyway.
func linesFrom(path string, from int64) (lines []string) {
	f, err := os.Open(filepath.Clean(path))
	if err != nil {
		return nil
	}
	defer f.Close() //nolint:errcheck // only read
	if sizeOf(path) < from {
		from = 0
	}
	b, err := io.ReadAll(io.NewSectionReader(f, from, saidMost))
	if err != nil {
		return nil
	}
	for l := range strings.SplitSeq(string(b), "\n") {
		if l = strings.TrimSpace(l); l != "" {
			lines = append(lines, redact.Shapes().String(l))
		}
	}
	return lines
}
