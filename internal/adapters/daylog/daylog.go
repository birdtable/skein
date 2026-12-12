// Package daylog is a day log: a file that starts anew at local
// midnight and keeps a count of days, written through timberjack, this
// package being its one importer in skein. The watch's keeps seven:
// cmd/skein hands Streams to the Engine's worker, which takes it with
// --log, and the Engine runs one worker for a fleet, so the file has one
// writer, as timberjack asks. skein-engine's own keeps [engine] log_keep,
// through StreamsKeeping, in the one Engine a user runs.
package daylog

import (
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/DeRuina/timberjack"

	"github.com/birdtable/skein/internal/kernel/clock"
)

// Kept is how many files the day log keeps: today's and six old ones.
const Kept = 7

// Logger is the day log at path, keeping keep files, today's among them, and
// at least one. An old file is named for path, the time it was set aside
// and why (watch-2026-12-05T00-00-00.000-time.log), "-size" for one that
// passed timberjack's 100 MB before midnight. The caller closes it.
func Logger(path string, keep int) *timberjack.Logger {
	return &timberjack.Logger{
		Filename:   path,
		RotateAt:   []string{"00:00"},
		MaxBackups: max(keep, 1) - 1,
		LocalTime:  true,
		FileMode:   0o600,
	}
}

// Streams sends what this process prints through os.Stdout and os.Stderr to
// the day log at path, each line led by its time in UTC (clock.Stamp), until
// the func it returns runs, which puts the streams back, writes what is left
// and closes the log. "" changes nothing.
// A panic's trace goes to fd 2 itself, which the login service keeps in its
// own file. It fails open (R9): with no pipe the streams stay as they are,
// and a chunk the log refuses goes to the stderr the process started with,
// so nothing printed is lost and no writer waits on a full pipe.
func Streams(path string) func() { return StreamsKeeping(path, Kept) }

// StreamsKeeping is Streams with a day log that keeps keep files, as the
// Engine's does, its count read from machine.toml. It makes the log's
// folder, to this account alone, where it is missing.
func StreamsKeeping(path string, keep int) func() {
	if path == "" {
		return func() {}
	}
	out, errOut := os.Stdout, os.Stderr //nolint:forbidigo // the process's own streams, which the day log takes over
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		_, _ = fmt.Fprintf(errOut, "the day log %s: %v; its lines stay on its streams\n", path, err) //nolint:errcheck // the stream is all there is
		return func() {}
	}
	r, w, err := os.Pipe()
	if err != nil {
		_, _ = fmt.Fprintf(errOut, "the day log %s: %v; its lines stay on its streams\n", path, err) //nolint:errcheck // the stream is all there is
		return func() {}
	}
	l := Logger(path, keep)
	done := make(chan struct{})
	go func() {
		defer close(done)
		drain(r, clock.NewStamped(l, nil), errOut)
	}()
	os.Stdout, os.Stderr = w, w //nolint:forbidigo // as above
	return func() {
		os.Stdout, os.Stderr = out, errOut //nolint:forbidigo // as above
		_ = w.Close()                      //nolint:errcheck // the drain ends on it
		<-done
		_ = r.Close() //nolint:errcheck // read to its end
		_ = l.Close() //nolint:errcheck // what it held is written
	}
}

// drain copies r to log until r ends, each chunk the log refuses to
// fallback instead, so r is always read.
func drain(r io.Reader, log, fallback io.Writer) {
	buf := make([]byte, 32<<10)
	for {
		n, err := r.Read(buf)
		if n > 0 {
			if _, werr := log.Write(buf[:n]); werr != nil {
				_, _ = fallback.Write(buf[:n]) //nolint:errcheck // the last place left
			}
		}
		if err != nil {
			return
		}
	}
}
