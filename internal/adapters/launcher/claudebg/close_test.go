package claudebg

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// Close is claude stop on the session's id, after the handle is checked:
// the session is gone, its record is marked closed, and closing it again,
// or closing a session claude does not hold, is no error. Another
// launcher's handle, and a key that would read as an option, are refused
// before claude runs. It never runs claude rm.
//
// What it costs when this fails: a park or a stop leaves the agent running,
// a second stop fails a round that had nothing left to do, or a handle from
// a bad file runs claude with a flag of its choosing.
func TestCloseStopsTheSessionAndIsNoErrorTwice(t *testing.T) { //nolint:paralleltest // serial: onTheFake sets the environment
	h := onTheFake(t)
	ctx := t.Context()
	mine := h.begun(t)
	for range 2 {
		if err := h.Close(ctx, mine, 0); err != nil {
			t.Fatalf("Close: %v", err)
		}
		if got := h.held(t, mine); got != spec.HoldGone {
			t.Errorf("a closed session is %v, want gone", got)
		}
	}
	if r, ok, err := h.recordOf(mine.Key); err != nil || !ok || r.Closed == nil {
		t.Errorf("the closed session's record: %+v, %v, %v; want it marked closed", r, ok, err)
	}
	if err := h.Close(ctx, spec.NewHandle(Name, "builder-3", "0a0a0a0a", nil), 0); err != nil {
		t.Errorf("a close of a session claude does not hold: %v, want none", err)
	}
	ran := h.calls(t)
	if !slices.Contains(ran, "stop "+mine.Key) || slices.ContainsFunc(ran, func(c string) bool { return strings.HasPrefix(c, "rm") }) {
		t.Errorf("claude was called as %q, want stop %s and never rm", ran, mine.Key)
	}
	for _, bad := range []spec.Handle{
		spec.NewHandle("tmux", "builder-2", mine.Key, nil),
		spec.NewHandle(Name, "builder-2", "--all", nil),
		{Launcher: Name, Agent: "builder-2", Key: mine.Key, Version: spec.HandleVersion + 1},
		{},
	} {
		if err := h.Close(ctx, bad, 0); err == nil {
			t.Errorf("a close of %+v ran", bad)
		}
	}
	if after := h.calls(t); len(after) != len(ran) {
		t.Errorf("a refused close still ran claude: %q", after[len(ran):])
	}
}

// A stop's close takes only a settled session of skein's own (R3, R2): one
// that is dirty is refused and still runs, a session a person started is
// refused whatever the handle says and still runs, and skein's own settled
// one is closed.
//
// What it costs when this fails: a stop ends an agent with unpushed work,
// or a person's own background session.
func TestASettledCloseTakesOnlySkeinsOwnSettledSession(t *testing.T) { //nolint:paralleltest // serial: onTheFake sets the environment
	h := onTheFake(t)
	ctx := t.Context()
	mine := h.begun(t)
	h.plant(t, "", "byhand", "scratch")
	dirty, unsettled := 3, settled()
	unsettled.Dirty = &dirty
	if err := h.CloseSettled(ctx, mine, 0, unsettled); !errors.Is(err, spec.ErrNotSettled) {
		t.Errorf("a close of a dirty session: %v, want ErrNotSettled", err)
	}
	theirs := spec.NewHandle(Name, "builder-2", "byhand", nil)
	if err := h.CloseSettled(ctx, theirs, 0, settled()); !errors.Is(err, spec.ErrOutside) || !strings.Contains(err.Error(), "scratch") {
		t.Errorf("a settled close of a person's session: %v, want ErrOutside naming it", err)
	}
	for _, still := range []spec.Handle{mine, theirs} {
		if got := h.held(t, still); got != spec.HoldHeld {
			t.Errorf("after the refused close %s is %v, want held", still.Key, got)
		}
	}
	if err := h.CloseSettled(ctx, mine, 0, settled()); err != nil {
		t.Fatalf("a settled close of skein's own session: %v", err)
	}
	if got := h.held(t, mine); got != spec.HoldGone {
		t.Errorf("the closed session is %v, want gone", got)
	}
}

// A dead close takes a session only once claude lists no process for it: a
// live one is refused with ErrNotDead and still runs, and one whose process
// ended outside skein is closed and its record marked.
//
// What it costs when this fails: a restart closes an agent that is still
// working (R3), or cannot clear one that crashed.
func TestADeadCloseTakesOnlyASessionWithNoProcess(t *testing.T) { //nolint:paralleltest // serial: onTheFake sets the environment
	h := onTheFake(t)
	ctx := t.Context()
	mine := h.begun(t)
	if err := h.CloseDead(ctx, mine); !errors.Is(err, spec.ErrNotDead) {
		t.Errorf("a dead close of a live session: %v, want ErrNotDead", err)
	}
	if got := h.held(t, mine); got != spec.HoldHeld {
		t.Fatalf("after the refused close the session is %v, want held", got)
	}
	if _, err := Exec(ctx, []string{Name, "stop", mine.Key}); err != nil {
		t.Fatal(err)
	}
	if err := h.CloseDead(ctx, mine); err != nil {
		t.Errorf("a dead close of a session with no process: %v", err)
	}
	if r, ok, err := h.recordOf(mine.Key); err != nil || !ok || r.Closed == nil {
		t.Errorf("its record: %+v, %v, %v; want it marked closed", r, ok, err)
	}
}

// Open is the line a person runs, claude attach on the session's short id,
// and nothing for another launcher's handle or a key claude would read as
// an option. It runs nothing.
//
// What it costs when this fails: skein open prints a line that attaches to
// nothing, or one that hands claude a flag.
func TestOpenIsClaudeAttachOnTheSessionsId(t *testing.T) {
	t.Parallel()
	var l Launcher
	cmd, ok := l.Open(spec.NewHandle(Name, "builder-2", "b2408302", nil))
	if !ok || argvLine(cmd.Argv) != "claude attach b2408302" {
		t.Errorf("Open: %q, %v; want claude attach b2408302", cmd.Argv, ok)
	}
	for _, none := range []spec.Handle{spec.NewHandle("tmux", "builder-2", "b2408302", nil), spec.NewHandle(Name, "builder-2", "--help", nil), {Launcher: Name}} {
		if cmd, ok := l.Open(none); ok {
			t.Errorf("Open of %+v: %q, want none", none, cmd.Argv)
		}
	}
}
