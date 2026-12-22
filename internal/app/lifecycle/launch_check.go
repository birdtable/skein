package lifecycle

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/birdtable/skein/internal/domain/state"
	"github.com/birdtable/skein/internal/kernel/clock"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// Launch is what LaunchCheck reads an agent's start by: the runtime's
// sessions as the plan read them (List), the liveness of a record's pid
// (Alive), the runtime, whose own command lines it reads where it is a
// spec.Claimer, and the agent: its name, its folder and the session it
// resumes, "" for a fresh start.
type Launch struct {
	List    func(context.Context) spec.SessionListing
	Alive   spec.Liveness
	Runtime spec.Runtime
	Name    string
	Dir     string
	Session string
}

// LaunchCheck is plan.Deps.Running: who runs agent l.Name now, read again
// as its start launches, through l.List, and, where l.Runtime reads its own
// command lines (spec.Claimer), the machine's lines of its program, from
// the process table the build wired. state.Running matches them, l.Alive
// checking each record's pid. What it could not read is an error, which
// refuses the launch: a home whose own list was not read among it, as the
// plan refuses one.
func LaunchCheck(ctx context.Context, l Launch) (string, error) {
	listed := l.List(ctx)
	if len(listed.NoList) > 0 {
		return "", fmt.Errorf("its session list: %s", strings.Join(listed.NoList, "; "))
	}
	var claims []spec.Session
	if c, ok := l.Runtime.(spec.Claimer); ok {
		var err error
		claims, err = claimsOf(ctx, c)
		switch {
		case errors.As(err, new(*spec.SlowRead)):
			return "", fmt.Errorf("the machine's %s command lines %w", c.Program(), err)
		case err != nil:
			return "", fmt.Errorf("the machine's %s command lines: %w", c.Program(), err)
		}
	}
	hs, unread := state.Running(listed.Reads, claims, state.Seat{Name: l.Name, Dir: l.Dir, Session: l.Session}, l.Alive, spec.WiredSameFolder())
	if len(unread) > 0 {
		return "", errors.New(strings.Join(unread, "; "))
	}
	parts := make([]string, len(hs))
	for i, h := range hs {
		parts[i] = fmt.Sprintf("pid %d", h.PID)
		if !h.Started.IsZero() {
			parts[i] += " (started " + clock.HM(h.Started) + ")"
		}
	}
	return strings.Join(parts, ", "), nil
}

// claimsOf are the live processes of c's program that open a session or a
// name, each as c reads its line, through the process table the build wired;
// the rest of a line is dropped here.
func claimsOf(ctx context.Context, c spec.Claimer) ([]spec.Session, error) {
	procs, err := spec.WiredProcesses()
	if err != nil {
		return nil, err
	}
	a, ok := procs.(spec.ArgsReader)
	if !ok {
		return nil, errors.New("the process table reads no command lines")
	}
	lines, err := a.Args(ctx, c.Program())
	if err != nil {
		return nil, err
	}
	var out []spec.Session
	for _, l := range lines {
		if id, name := c.Claim(l.Argv); id != "" || name != "" {
			out = append(out, spec.Session{PID: l.PID, SessionID: id, Name: name})
		}
	}
	return out, nil
}
