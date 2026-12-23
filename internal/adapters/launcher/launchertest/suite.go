// Package launchertest is the Launcher's contract (5, 7.5): one
// suite every launcher runs, the fake included, and a launcher another
// owner writes runs it too. Start hosts a session as the process the
// handle leads to, Open names the line a person runs to reach it, a stop
// takes a settled session only (R3) while a park closes one with no
// stand-down, Send reaches the session, and List holds what skein
// started while Outside holds what it did not (R2). ListAll holds both, each
// once, for the machine cap (listall.go).
//
// What the suite cannot read through spec.Launcher a Case hands it: the
// pid the launcher's session names, and the process the session runs as,
// read apart from the launcher, from the process table.
package launchertest

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// Project is the project every session the suite starts is labelled for,
// and Other one it starts none for.
const (
	Project = "acme"
	Other   = "acme-web"
	Agent   = "builder-2"
)

// A Case is one launcher under the suite, made fresh for each row.
type Case struct {
	Launcher spec.Launcher
	// Command is what Start hosts: a program the launcher can run.
	Command spec.Command
	// PID is the pid of h's session as the launcher names it; nil for a
	// launcher that names none, whose pid row is skipped, saying so.
	PID func(ctx context.Context, h spec.Handle) (int, error)
	// Runs is the pid of the process h's session runs as, read from the
	// process table, never through the launcher.
	Runs func(ctx context.Context, h spec.Handle) (int, error)
	// Outside makes a session in the launcher, called name, that skein did
	// not start; nil for a launcher that hosts none a test can make.
	Outside func(ctx context.Context, name string) error
	// Restart ends what the launcher's program hosts and brings the program
	// back as a restart of the machine does, with whatever it shows again by
	// itself, and Tabs is how many places it then shows for Agent; nil for a
	// launcher whose stand-in plays no restart, whose row is skipped.
	Restart func(ctx context.Context) error
	Tabs    func() (int, error)
	// LeavesOutside is a launcher whose ListAll cannot tell a session skein
	// did not start from a person's own terminal: the listall row checks
	// that it leaves it out and that Outside names it.
	LeavesOutside bool
	// Skip is the rows this launcher's stand-in cannot serve, each with
	// why, said as the row is skipped.
	Skip map[string]string
}

// Run runs the contract against the launcher each call of mk makes.
func Run(t *testing.T, mk func(t *testing.T) Case) {
	t.Helper()
	for _, r := range []struct {
		name string
		row  func(t testing.TB, c Case)
	}{
		{"start", Start},
		{"open", open},
		{"close", Closes},
		{"send", send},
		{"list", list},
		{"outside", outside},
		{"listall", ListAll},
		{"restart", restart},
	} {
		t.Run(r.name, func(t *testing.T) {
			c := mk(t)
			if why, ok := c.Skip[r.name]; ok {
				t.Skip(why)
			}
			r.row(t, c)
		})
	}
}

// started is a session Start hosted for Agent, closed when the row ends.
func started(t testing.TB, c Case) spec.Handle {
	t.Helper()
	h, err := c.Launcher.Start(t.Context(), Project, Agent, c.Command)
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	t.Cleanup(func() { _ = c.Launcher.CloseSettled(context.WithoutCancel(t.Context()), h, 0, settled()) }) //nolint:errcheck // the row's own leftover; a close that failed is the close row's to say
	return h
}

// settled is the proof of an agent clean, pushed and stood down.
func settled() spec.Settled {
	zero := 0
	return spec.Settled{Agent: Agent, Dirty: &zero, Unpushed: &zero, StoodDown: true}
}

// Start is the start row: the handle is the launcher's, for the agent, in
// this build's shape; the launcher holds it; and the pid it names is the
// process the session runs as. It is exported so a test can show the row
// fails a launcher that names another pid.
func Start(t testing.TB, c Case) {
	t.Helper()
	h := started(t, c)
	if h.Launcher != c.Launcher.Name() || h.Agent != Agent || h.Key == "" || h.Version != spec.HandleVersion {
		t.Errorf("Start's handle %+v: want launcher %s, agent %s, a key, version %d", h, c.Launcher.Name(), Agent, spec.HandleVersion)
	}
	if hold, _, err := c.Launcher.State(t.Context(), h); err != nil || hold.Is != spec.HoldHeld {
		t.Errorf("a started session's state: %+v, %v; want held", hold, err)
	}
	if c.PID == nil {
		t.Skip("this launcher names no pid for its session, so the pid row is unread")
	}
	pid, err := c.PID(t.Context(), h)
	if err != nil {
		t.Fatalf("the launcher's pid of %s: %v", h.Key, err)
	}
	runs, err := c.Runs(t.Context(), h)
	if err != nil {
		t.Fatalf("the process %s runs as: %v", h.Key, err)
	}
	if pid <= 1 || pid != runs {
		t.Errorf("the launcher names pid %d for %s, and the process table says it runs as %d", pid, h.Key, runs)
	}
}

// restart: after a restart of the machine a start leaves one session of the
// agent and one place for it, none of the old ones a click could wake.
func restart(t testing.TB, c Case) {
	t.Helper()
	if c.Restart == nil {
		t.Skip("this launcher's stand-in plays no restart, so what its program brings back is unread")
	}
	old := started(t, c)
	for round := range 2 {
		if err := c.Restart(t.Context()); err != nil {
			t.Fatal(err)
		}
		if hold, _, err := c.Launcher.State(t.Context(), old); err != nil || hold.Is != spec.HoldGone {
			t.Errorf("round %d: the session from before the restart: %+v, %v; want gone", round, hold, err)
		}
		old = started(t, c)
		if hs, err := c.Launcher.List(t.Context(), Project); err != nil || len(hs) != 1 || hs[0].Key != old.Key {
			t.Errorf("round %d: List after the start: %+v, %v; want %s alone", round, hs, err, old.Key)
		}
		if n, err := c.Tabs(); err != nil || n != 1 {
			t.Errorf("round %d: %d places for the agent, %v; want 1", round, n, err)
		}
	}
}

// open: a session the launcher holds opens by a line a person runs; a
// handle of another launcher's does not.
func open(t testing.TB, c Case) {
	t.Helper()
	h := started(t, c)
	if cmd, ok := c.Launcher.Open(h); !ok || len(cmd.Argv) == 0 || cmd.Argv[0] == "" {
		t.Errorf("Open of a held session: %+v, %v; want a line to run", cmd, ok)
	}
	other := h
	other.Launcher = "not-" + h.Launcher
	if cmd, ok := c.Launcher.Open(other); ok {
		t.Errorf("Open of another launcher's handle: %+v, want none", cmd)
	}
}

// Closes is the close row, a stop and then a park. A stop takes a settled
// session only (R3): one not settled is refused and still held, a settled
// one is closed and gone, and closing it again is no error. A park closes
// a session with no stand-down, which is the caller's to judge:
// the launcher closes it and reads it gone, and a second close is no
// error. List may still hold it, as Superset keeps a workspace for the
// resume. It is exported so a test can show the row fails a launcher that
// refuses a park.
func Closes(t testing.TB, c Case) {
	t.Helper()
	h := started(t, c)
	dirty := 3
	unsettled := settled()
	unsettled.Dirty = &dirty
	if err := c.Launcher.CloseSettled(t.Context(), h, 0, unsettled); !errors.Is(err, spec.ErrNotSettled) {
		t.Errorf("a close of a dirty session: %v, want ErrNotSettled", err)
	}
	if hold, _, err := c.Launcher.State(t.Context(), h); err != nil || hold.Is != spec.HoldHeld {
		t.Errorf("a refused close left %+v, %v; want it held", hold, err)
	}
	if err := c.Launcher.CloseSettled(t.Context(), h, 0, settled()); err != nil {
		t.Fatalf("a close of a settled session: %v", err)
	}
	if hold, _, err := c.Launcher.State(t.Context(), h); err != nil || hold.Is != spec.HoldGone {
		t.Errorf("a closed session's state: %+v, %v; want gone", hold, err)
	}
	if err := c.Launcher.CloseSettled(t.Context(), h, 0, settled()); err != nil {
		t.Errorf("a second close: %v, want none", err)
	}
	p := started(t, c)
	if err := c.Launcher.Close(t.Context(), p, 0); err != nil {
		t.Fatalf("a park, a close with no stand-down: %v", err)
	}
	if hold, _, err := c.Launcher.State(t.Context(), p); err != nil || hold.Is != spec.HoldGone {
		t.Errorf("a parked session's state: %+v, %v; want gone", hold, err)
	}
	if err := c.Launcher.Close(t.Context(), p, 0); err != nil {
		t.Errorf("a second park: %v, want none", err)
	}
}

// send: where the launcher's Caps say it sends, text reaches a held
// session and a closed one is an error; where they say not, it is
// ErrNotSupported.
func send(t testing.TB, c Case) {
	t.Helper()
	h := started(t, c)
	err := c.Launcher.Send(t.Context(), h, "Pick up your next ticket.")
	if !c.Launcher.Capabilities().Send {
		if !errors.Is(err, spec.ErrNotSupported) {
			t.Errorf("Send without the cap: %v, want ErrNotSupported", err)
		}
		return
	}
	if err != nil {
		t.Errorf("Send to a held session: %v", err)
	}
	if err := c.Launcher.CloseSettled(t.Context(), h, 0, settled()); err != nil {
		t.Fatal(err)
	}
	if err := c.Launcher.Send(t.Context(), h, "anyone there?"); err == nil {
		t.Error("Send to a closed session: no error")
	}
}

// list: the project's listing holds the session by its key, and another
// project's does not.
func list(t testing.TB, c Case) {
	t.Helper()
	h := started(t, c)
	if hs, err := c.Launcher.List(t.Context(), Project); err != nil || !holds(hs, h.Key) {
		t.Errorf("List(%s): %+v, %v; want %s", Project, hs, err, h.Key)
	}
	if hs, err := c.Launcher.List(t.Context(), Other); err != nil || holds(hs, h.Key) {
		t.Errorf("List(%s): %+v, %v; want no %s", Other, hs, err, h.Key)
	}
}

// outside: a session skein did not start is in Outside and never in List,
// and skein's own is in List and never in Outside (R2).
func outside(t testing.TB, c Case) {
	t.Helper()
	if c.Outside == nil {
		t.Skip("this launcher hosts no session a test can make outside skein")
	}
	h := started(t, c)
	const mine = "scratch"
	if err := c.Outside(t.Context(), mine); err != nil {
		t.Fatalf("a session skein did not start: %v", err)
	}
	outs, err := c.Launcher.Outside(t.Context(), Project)
	if err != nil {
		t.Fatalf("Outside: %v", err)
	}
	names := make([]string, 0, len(outs))
	for _, o := range outs {
		names = append(names, o.Name)
	}
	if !slices.Contains(names, mine) || slices.Contains(names, h.Key) {
		t.Errorf("Outside(%s): %v; want %s and not %s", Project, names, mine, h.Key)
	}
	hs, err := c.Launcher.List(t.Context(), Project)
	if err != nil || holds(hs, mine) || !holds(hs, h.Key) {
		t.Errorf("List(%s): %+v, %v; want %s and not %s", Project, hs, err, h.Key, mine)
	}
}

// holds is whether hs holds a handle keyed key.
func holds(hs []spec.Handle, key string) bool {
	return slices.ContainsFunc(hs, func(h spec.Handle) bool { return h.Key == key })
}
