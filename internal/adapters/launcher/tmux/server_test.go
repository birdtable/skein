package tmux

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/go-proc/proc"

	"github.com/birdtable/skein/internal/kernel/step"
)

// The session host starts broken out of skein's job and at the system's
// ordinary priority (PriorityReset), so the psmux server it brings up outlives
// the worker. Where that priority cannot be held, as on Unix from a caller
// whose nice is not 0, it starts again at the caller's own, breakaway kept;
// where no job in the chain allows breakaway it says so plainly and nothing
// else is tried.
//
// What it costs when this fails: every agent session dies when the worker's
// call ends and on skein fleet stop, or a start the system could hold is refused, or
// a refused breakaway is reported as some inner error nobody can act on.
func TestTheSessionHostStartBreaksAwayAndResetsItsPriority(t *testing.T) {
	t.Parallel()

	var seen []proc.Detached
	record := func(d proc.Detached) { seen = append(seen, d) }

	seen = nil
	held := func(d proc.Detached) (proc.Tree, error) { record(d); return proc.Tree{}, nil }
	if _, err := startBrokenAway(held, proc.Detached{Breakaway: true, Priority: proc.PriorityReset}); err != nil {
		t.Fatal(err)
	}
	if len(seen) != 1 || !seen[0].Breakaway || seen[0].Priority != proc.PriorityReset {
		t.Errorf("a held start tried %+v, want one broken-away start at the ordinary priority", seen)
	}

	seen = nil
	retry := func(d proc.Detached) (proc.Tree, error) {
		record(d)
		if d.Priority == proc.PriorityReset {
			return proc.Tree{}, fmt.Errorf("the caller's nice is 9: %w", proc.ErrNotHeld)
		}
		return proc.Tree{}, nil
	}
	if _, err := startBrokenAway(retry, proc.Detached{Breakaway: true, Priority: proc.PriorityReset}); err != nil {
		t.Fatal(err)
	}
	var tried []proc.Priority
	for _, d := range seen {
		tried = append(tried, d.Priority)
		if !d.Breakaway {
			t.Errorf("a priority retry dropped breakaway: %+v", d)
		}
	}
	if want := []proc.Priority{proc.PriorityReset, proc.PriorityNormal}; !slices.Equal(tried, want) {
		t.Errorf("an unheld priority tried %v, want %v", tried, want)
	}

	seen = nil
	refuse := func(d proc.Detached) (proc.Tree, error) {
		record(d)
		return proc.Tree{}, fmt.Errorf("the worker's job: %w", proc.ErrNoBreakaway)
	}
	_, err := startBrokenAway(refuse, proc.Detached{Breakaway: true, Priority: proc.PriorityReset})
	if !errors.Is(err, proc.ErrNoBreakaway) || !strings.Contains(err.Error(), "could not start outside skein's job") {
		t.Errorf("a refused breakaway said %v, want a clear error wrapping ErrNoBreakaway", err)
	}
	if len(seen) != 1 {
		t.Errorf("a refused breakaway was retried %d times, want none", len(seen)-1)
	}

	seen = nil
	boom := errors.New("boom")
	if _, err := startBrokenAway(func(d proc.Detached) (proc.Tree, error) { record(d); return proc.Tree{}, boom }, proc.Detached{Breakaway: true, Priority: proc.PriorityReset}); !errors.Is(err, boom) || len(seen) != 1 {
		t.Errorf("a plain error gave %v after %d starts, want it through after one", err, len(seen))
	}
}

// A panic in the wait for tmux's client ends the round it was started in, and
// is still handed on, so the start that waits for it returns.
//
// What it costs when this fails: the panic ends every fleet's process, or the
// start waits for good on an answer that never comes.
func TestAPanicInTheWaitForTheClientIsHandedOn(t *testing.T) {
	t.Parallel()
	var got error
	err := step.Run(t.Context(), step.Limits{Limit: time.Minute, Grace: 10 * time.Second}, func(ctx context.Context) error {
		got = (<-waitFor(ctx, func() (*os.ProcessState, error) { panic("the wait broke") })).err
		return nil
	})
	var handed, ended *step.Panic
	if !errors.As(got, &handed) {
		t.Errorf("the wait handed on %v, want its panic", got)
	}
	if !errors.As(err, &ended) {
		t.Errorf("the round ended with %v, want the panic", err)
	}
}

// The server is started out of the worker's job, and lets a process of its
// sessions leave its own.
//
// What it costs when this fails: on Windows the sessions end with the worker,
// or skein job --detach is refused in every agent's shell, and a gate longer
// than a tool call has no verdict there.
func TestTheServerLeavesItsCallersJobAndLetsARunLeaveIts(t *testing.T) {
	t.Parallel()
	args, env := []string{"new-session", "-d"}, []string{"A=1"}
	program := filepath.FromSlash("/box/tmux")
	d := serverTree(program, args, "/w", env, nil)
	if !d.Breakaway || !d.AllowBreakaway || d.Priority != proc.PriorityReset {
		t.Errorf("started as %+v", d)
	}
	if d.Path != program || d.Dir != "/w" || !slices.Equal(d.Args, args) || !slices.Equal(d.Env, env) {
		t.Errorf("started as %+v", d)
	}
}
