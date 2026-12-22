package worker

// The watchdog: a fleet's round that runs past its limit, or an
// Engine whose door does not answer its own check, cannot be ended from
// inside the work that hangs, so the process ends: it leaves every
// goroutine's stack in its log, which is what a person reads to find
// where it hung, and exits failed. A worker's end is the Engine's to run
// again (keep, after Again); the Engine's is its unit's (restart). A round of
// a loop inside the Engine ends its fleet's step alone, which the Engine
// runs again as it does a worker.
// And the time each fleet's last round finished, kept in the Engine's
// folder, where status reads it.

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime/pprof"
	"strings"
	"time"

	"github.com/birdtable/go-files/write"

	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/step"
)

// hung is the exit code of a process the watchdog ended: failed, as
// skein's table has it, which its unit and the Engine both start again.
func hung() int { return ending.Code(ending.Failed) }

// Stacks writes why and what ends for it, then every goroutine's stack, to w.
func Stacks(w io.Writer, why, ends string) {
	_, _ = fmt.Fprintf(w, "%s: every goroutine's stack follows, and %s\n", why, ends) //nolint:errcheck // the log is the one place to say it
	_ = pprof.Lookup("goroutine").WriteTo(w, 2)                                       //nolint:errcheck // as above
}

// hang is what the watchdog does at a hang: the stacks to log, then the
// end. A test hands its own.
type hang func(log io.Writer, why string)

// end writes the stacks to log and ends the process with Hung.
func end(log io.Writer, why string) {
	Stacks(log, why, fmt.Sprintf("the process ends with %d", hung()))
	os.Exit(hung()) //nolint:forbidigo,revive // go.errors.4: a hung process can't end the work it hangs in, so it ends itself; the Engine or its unit starts it again
}

// overrun is end for a loop inside the Engine, in ctx's step: it ends that
// step, which is left behind where the round does not return, and the other
// fleets' loops run on.
func overrun(ctx context.Context) hang {
	return func(log io.Writer, why string) {
		Stacks(log, why, "this fleet's loop ends")
		step.Overrun(ctx, why)
	}
}

// Rounds bounds each round of the fleet fleet, under skein's state folder
// state, to limit: the func it returns arms the bound for the round why
// starts, and the func that returns disarms it as the round ends, and
// keeps when it finished. A round past limit ends the process, or where ctx
// is a step's, a loop's inside the Engine, that step; its stacks in log.
func Rounds(ctx context.Context, state, fleet string, limit time.Duration, log io.Writer) func(why string) (done func()) {
	h := hang(end)
	if step.Within(ctx) {
		h = overrun(ctx)
	}
	return rounds(state, fleet, limit, log, h, time.Now)
}

func rounds(state, fleet string, limit time.Duration, log io.Writer, h hang, now func() time.Time) func(string) func() {
	return func(why string) func() {
		t := time.AfterFunc(limit, func() {
			h(log, fmt.Sprintf("%s's round (%s) ran past engine.round_limit, %s", fleet, why, limit))
		})
		return func() {
			if t.Stop() {
				_ = Finished(state, fleet, now()) //nolint:errcheck // a time not kept is status's "none kept"; the round ran
			}
		}
	}
}

// Door checks, every every until ctx ends, that up answers within limit,
// and ends the process, its stacks in log, at the first that does not.
func Door(ctx context.Context, limit, every time.Duration, up func(context.Context) error, log io.Writer) {
	door(ctx, limit, every, up, log, end)
}

func door(ctx context.Context, limit, every time.Duration, up func(context.Context) error, log io.Writer, h hang) {
	tick := time.NewTicker(every)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		answered := make(chan error, 1)
		cctx, cancel := context.WithTimeout(ctx, limit)
		go func() { answered <- up(cctx) }()
		var err error
		select {
		case err = <-answered:
		case <-time.After(limit + time.Second): // up that ignores its context is hung too
			err = context.DeadlineExceeded
		}
		cancel()
		if err != nil && ctx.Err() == nil {
			h(log, fmt.Sprintf("the Engine's door did not answer its own check within engine.door_limit, %s: %v", limit, err))
			return
		}
	}
}

// Finished keeps at as the time fleet's last round finished, in the file
// status reads it from.
func Finished(state, fleet string, at time.Time) error {
	path, err := paths.Dirs{State: state}.LastRound(fleet)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return write.File(path, []byte(at.UTC().Format(time.RFC3339)+"\n"), write.Mode(0o600))
}

// LastRound is when fleet's last round finished, as Finished kept it, the
// zero time when none has.
func LastRound(state, fleet string) (time.Time, error) {
	path, err := paths.Dirs{State: state}.LastRound(fleet)
	if err != nil {
		return time.Time{}, err
	}
	b, err := os.ReadFile(path) //nolint:gosec // skein's own state file, its name checked by paths
	if errors.Is(err, fs.ErrNotExist) {
		return time.Time{}, nil
	}
	if err != nil {
		return time.Time{}, err
	}
	return time.Parse(time.RFC3339, strings.TrimSpace(string(b)))
}
