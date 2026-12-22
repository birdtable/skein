package main

// Each fleet's watch log where its loop runs in this process. A worker sends
// its whole process's streams to its fleet's log (daylog.Streams); here one
// process has every fleet's loop and the Engine's own log beside them, so a
// fleet's lines go to its log through its own session and the streams stay
// the Engine's.

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"sync"

	look "github.com/birdtable/go-console/ui"

	"github.com/birdtable/skein/internal/adapters/daylog"
	"github.com/birdtable/skein/internal/cli/cmd"
	"github.com/birdtable/skein/internal/kernel/clock"
)

// loopLogs are the watch logs of the fleets under state, each opened at its
// first session and held until close, so each file has one writer. A line a
// log refuses goes to errw, the Engine's own stream, so none is lost.
type loopLogs struct {
	state string
	errw  io.Writer

	mu   sync.Mutex
	logs map[string]fleetLog
}

// fleetLog is one fleet's log, its lines stamped, and what closes it.
type fleetLog struct {
	io.Writer
	io.Closer
}

// session is a round of project's session: plain, as a file's lines are,
// and written to its fleet's log.
func (l *loopLogs) session(project string) *look.Session {
	w := l.of(project)
	return cmd.NewConsole(look.On(look.Terminal{}), look.Out(w), look.Err(w))
}

// of is project's log.
func (l *loopLogs) of(project string) io.Writer {
	l.mu.Lock()
	defer l.mu.Unlock()
	if w, ok := l.logs[project]; ok {
		return w
	}
	path := filepath.Join(l.state, project, watchLog)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return l.errw // tried again at the next round
	}
	day := daylog.Logger(path, daylog.Kept)
	w := fleetLog{Writer: orElse{clock.NewStamped(day, nil), l.errw}, Closer: day}
	if l.logs == nil {
		l.logs = map[string]fleetLog{}
	}
	l.logs[project] = w
	return w
}

// close closes every log, once the loops have ended.
func (l *loopLogs) close() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	var errs []error
	for _, w := range l.logs {
		errs = append(errs, w.Close())
	}
	l.logs = nil
	return errors.Join(errs...)
}

// orElse writes to the first, and what it refuses to the second.
type orElse struct {
	io.Writer
	other io.Writer
}

// Write is io.Writer's.
func (o orElse) Write(p []byte) (int, error) {
	if n, err := o.Writer.Write(p); err == nil {
		return n, nil
	}
	return o.other.Write(p)
}
