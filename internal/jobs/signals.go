package jobs

// A job's signals: skein job keeps a command, and what it starts, from
// signalling a process outside the job, so a test's kill by a wrong number
// ends nothing of the user's.

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/kernel/ending"
	kspec "github.com/birdtable/skein/internal/kernel/spec"
)

// ErrNotConfined is a run refused, its command not started, because its
// signals can't be kept to its own processes.
var ErrNotConfined = errors.New("not run: skein can't keep this command's signals to its own processes")

// Signals is how one run's signals are held.
type Signals struct {
	job   string
	block kspec.SignalBlock // nil runs the command with no block
	// Open is why the command may signal any process of the user's, "" where
	// it can't.
	Open string
}

// noBlock is why a run is open on a system skein has no block for.
const noBlock = "skein confines a job's signals on macOS and Linux only"

// SignalsOf is how a run of the job named name is held by b, nil on a system
// with no block, where the run is open, as it is on a host that gives none
// (spec.ErrNoBlockHere). The error, which matches ErrNotConfined, is a block
// that can't be set here.
func SignalsOf(name string, j roster.Job, b kspec.SignalBlock) (*Signals, error) {
	s := &Signals{job: name}
	switch {
	case j.SignalsOutside:
		s.Open = fmt.Sprintf("[jobs.%s] in machine.toml sets signals_outside = true", name)
		return s, nil
	case b == nil:
		s.Open = noBlock
		return s, nil
	}
	switch err := b.Check(); {
	case errors.Is(err, kspec.ErrNoBlockHere):
		s.Open = err.Error()
		return s, nil
	case err != nil:
		return nil, s.refused(err.Error())
	}
	s.block = b
	return s, nil
}

// refused is ErrNotConfined with why, and the setting that lifts it.
func (s *Signals) refused(why string) error {
	return fmt.Errorf("%w: %s. A job that has to signal other processes sets signals_outside = true under [jobs.%s] in machine.toml", ErrNotConfined, why, s.job)
}

// run runs argv through host, behind the block where s has one. dir is the
// run's own temp folder, where the step says why it could not set it.
func (s *Signals) run(ctx context.Context, host kspec.JobHost, run Run, dir string, argv []string, record ...func(tree string) error) (int, error) {
	say := func(line string) {
		if run.Out != nil {
			_, _ = fmt.Fprintf(run.Out, "skein: %s\n", line) //nolint:errcheck // a stderr that fails has no one to tell
		}
	}
	switch {
	case s == nil:
		return host(ctx, run.Out, argv, record...)
	case s.block == nil:
		say(openNote(s.Open))
		return host(ctx, run.Out, argv, record...)
	case len(argv) == 0:
		return 0, errors.New("no command to run")
	}
	m, err := kspec.WiredJobMachine()
	if err != nil {
		return 127, err
	}
	program, err := m.Program(argv[0])
	if err != nil {
		return 127, err
	}
	report := filepath.Join(dir, "signals-not-confined")
	code, err := host(ctx, run.Out, s.block.Argv(report, program, argv[1:]), record...)
	why, unread := os.ReadFile(report) //nolint:gosec // a name this run made, in its own folder
	switch {
	case unread == nil:
		return ending.Code(ending.Refused), s.refused(strings.TrimSpace(string(why)))
	case !errors.Is(unread, fs.ErrNotExist):
		return code, errors.Join(err, fmt.Errorf("whether the command ran is unread: %w", unread))
	case code != 0:
		say(confinedNote + s.block.Refuses())
	}
	return code, err
}

// confinedNote is skein job's line after a red run behind the block, for a
// command that failed because of it.
const confinedNote = "this run could signal only its own processes. If that is why it failed: a signal to any other process is refused, and so is a program that "

// openNote is skein job's line for a run that may signal any process.
func openNote(why string) string {
	return "this run is not confined, it can signal any process of yours: " + why
}

// OpenMark is what the slots' listing adds to a holder whose command may
// signal any process of the user's: "" where it can't.
func OpenMark(h Holder) string {
	if h.Unconfined == "" {
		return ""
	}
	return " (signals not confined)"
}

// OutsideJobs is check's, doctor's and skein job's line for each job of js
// with signals_outside = true, by name.
func OutsideJobs(js map[string]roster.Job) []string {
	var out []string
	for _, name := range slices.Sorted(maps.Keys(js)) {
		if js[name].SignalsOutside {
			out = append(out, name+": signals_outside = true, so its commands can signal any process of yours")
		}
	}
	return out
}

// BlockWarning is doctor's line where b can't be set, so that skein job
// refuses every job that has not set signals_outside, or where the host gives
// no block and jobs run unheld: "" where it can, and where the system has none.
func BlockWarning(b kspec.SignalBlock) string {
	if b == nil {
		return ""
	}
	switch err := b.Check(); {
	case errors.Is(err, kspec.ErrNoBlockHere):
		return "skein job does not keep a command's signals to its own processes here: " + err.Error()
	case err != nil:
		return "skein job refuses every job without signals_outside = true: it can't keep a command's signals to its own processes: " + err.Error()
	}
	return ""
}
