package proc

// The command lines of one program, for the runtime that
// names it (R8), which reads its own flags from them and drops the rest.
// They are never shown or logged: arguments are where secrets travel, and
// ReadTable never reads them. go-proc's Cmdlines reads them on every system, so nothing here is decided by the system's name.

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	gp "github.com/birdtable/go-proc/proc"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// argsWait is the longest Args waits for the listing: on Linux a process can
// stall the read of its own command line, and Cmdlines has no bound of its
// own. A start waits that long on a machine near its limit, never forever.
var argsWait = 15 * time.Second //nolint:gochecknoglobals // test seam: the bound

// cmdlines is go-proc's listing of every process's command line.
var cmdlines = gp.Cmdlines //nolint:gochecknoglobals // test seam: a table that stalls

// Args are the live processes whose program's base name is program, each
// with its command line, as go-proc's Cmdlines reads them. It is an error
// when the listing could not be read whole, and the read ends with ctx or
// after argsWait, a *spec.SlowRead.
func Args(parent context.Context, program string) ([]spec.ProcArgs, error) {
	began := time.Now()
	bound, list := argsWait, cmdlines // the goroutine Args leaves reads nothing shared
	ctx, cancel := context.WithTimeout(parent, bound)
	defer cancel()
	type listing struct {
		lines []gp.Cmdline
		err   error
	}
	done := make(chan listing, 1)
	// The read runs in a goroutine Args can leave, as Cmdlines asks of a
	// caller that can't wait; it ends when the stalled read does.
	go func() {
		lines, err := list()
		done <- listing{lines, err}
	}()
	select {
	case <-ctx.Done():
		if parent.Err() != nil {
			return nil, fmt.Errorf("the command lines: %w", parent.Err())
		}
		return nil, &spec.SlowRead{Took: time.Since(began), Bound: bound}
	case l := <-done:
		return argsOf(l.lines, l.err, program)
	}
}

// argsOf keeps the lines of program from Cmdlines' listing. A listing cut at
// go-proc's budget is an error, never the lines read before it: a process it
// left out would read as not running, where it is unknown (R5), and a start
// would go ahead beside a claude holding its session (R4). So is a listing
// with no process at all, which at least this one would be.
func argsOf(lines []gp.Cmdline, err error, program string) ([]spec.ProcArgs, error) {
	switch {
	case errors.Is(err, gp.ErrCmdlinesBudget):
		return nil, fmt.Errorf("the command lines past the first %d are unread: %w", len(lines), err)
	case errors.Is(err, gp.ErrCmdlinesUnread):
		// A pid left unread may be a claude holding the session: unknown, not absent.
		if un, ok := errors.AsType[*gp.CmdlinesUnreadError](err); ok {
			return nil, fmt.Errorf("%d processes' command lines could not be read in time (pids %v), so whether one of them runs %s is unknown: %w", len(un.Pids), un.Pids, program, err)
		}
		return nil, fmt.Errorf("some processes' command lines could not be read in time, so whether one of them runs %s is unknown: %w", program, err)
	case err != nil:
		return nil, err
	case len(lines) == 0:
		return nil, errors.New("no process's command line could be read")
	}
	var got []spec.ProcArgs
	for _, l := range lines {
		if len(l.Argv) == 0 {
			continue
		}
		if argv, ok := programLine(l.Argv, program); ok {
			got = append(got, spec.ProcArgs{PID: l.Pid, Argv: argv})
		}
	}
	return got, nil
}

// entries are the npm entry scripts of program, by its name: the script
// node runs, through the npm shim or by hand, for an npm install. A
// launch check that missed those would let two processes open one
// transcript (R4).
func entries(program string) []string {
	if program == "claude" {
		return []string{"@anthropic-ai/claude-code/cli.js"}
	}
	return nil
}

// programLine is argv as program's command line: as it is where argv's first
// word is program's image; for node's, from the argument that names
// program's entry script on, so that script stands where the program would
// and node's own flags are dropped; and no line at all otherwise.
func programLine(argv []string, program string) ([]string, bool) {
	if isImage(base(argv[0]), program) {
		return argv, true
	}
	if !isImage(base(argv[0]), "node") {
		return nil, false
	}
	for i, a := range argv {
		a = strings.ToLower(strings.ReplaceAll(a, `\`, "/"))
		for _, e := range entries(program) {
			if strings.HasSuffix(a, e) {
				return argv[i:], true
			}
		}
	}
	return nil, false
}

// base is the last element of a program's path, split at either separator:
// a Windows command line names its image with backslashes.
func base(path string) string {
	return path[strings.LastIndexAny(path, `/\`)+1:]
}

// isImage is whether name, a program's base name, is program's: Windows
// names it with its .exe and folds case.
func isImage(name, program string) bool {
	return strings.EqualFold(strings.TrimSuffix(strings.ToLower(name), ".exe"), program)
}
