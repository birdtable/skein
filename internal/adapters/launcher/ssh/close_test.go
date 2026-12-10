package ssh

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// A close on another machine goes only to a settled session with skein's
// labels there. An unsettled one is refused, saying what is unsaved, before
// ssh is run at all, so even a host that cannot be reached is not asked; a
// session a person made on the host is never closed, settled or not; a
// settled session of skein's is closed, and closing it again is no error.
//
// What it costs when this fails: an agent on a box is ended with work it
// never pushed, or a person's own session on that box is closed (R2, R3).
func TestCloseSettled(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	zero, two, one := 0, 2, 1
	settled := spec.Settled{Agent: "builder-2", Dirty: &zero, Unpushed: &zero, StoodDown: true}
	unsaved := spec.Settled{Agent: "builder-2", Dirty: &two, Unpushed: &one}

	remote := &remoteTmux{t: t, host: "box", sessions: map[string]map[string]string{}}
	rec := &recording{next: remote.run}
	l := &Launcher{Host: "box", Run: rec.run}
	h, err := l.Start(ctx, "acme", "builder-2", spec.Command{Argv: []string{"claude"}})
	if err != nil {
		t.Fatal(err)
	}
	before := rec.reached()
	err = l.CloseSettled(ctx, h, 0, unsaved)
	if !errors.Is(err, spec.ErrNotSettled) || !strings.Contains(err.Error(), "dirty (2 files) and 1 commit unpushed and not stood down") {
		t.Errorf("an unsettled close: %v, want it refused saying what is unsaved", err)
	}
	if rec.reached() != before || remote.sessions["acme_builder-2"] == nil {
		t.Errorf("an unsettled close ran ssh %d times, or the session went", rec.reached()-before)
	}

	down := &recording{next: func(_ context.Context, argv []string) ([]byte, error) {
		return nil, &ExitError{Argv: argv, Status: 255, Stderr: "no route to host"}
	}}
	gone := &Launcher{Host: "down", Run: down.run}
	off := spec.NewHandle("ssh", "builder-2", "acme_builder-2", handleState{Host: "down"})
	if err := gone.CloseSettled(ctx, off, 0, unsaved); !errors.Is(err, spec.ErrNotSettled) || down.reached() != 0 {
		t.Errorf("an unsettled close on a host that cannot be reached: %v, ssh run %d times, want refused before ssh", err, down.reached())
	}

	remote.mu.Lock()
	remote.sessions["acme_mine"] = map[string]string{}
	remote.mu.Unlock()
	mine := spec.NewHandle("ssh", "mine", "acme_mine", handleState{Host: "box"})
	if err := l.CloseSettled(ctx, mine, 0, settled); !errors.Is(err, spec.ErrOutside) || remote.sessions["acme_mine"] == nil {
		t.Errorf("a settled close of a person's own session: %v, want it refused and the session kept", err)
	}

	if err := l.CloseSettled(ctx, h, 0, settled); err != nil || remote.sessions["acme_builder-2"] != nil {
		t.Errorf("a settled close: %v, and the session is still there: %t", err, remote.sessions["acme_builder-2"] != nil)
	}
	if err := l.CloseSettled(ctx, h, 0, settled); err != nil {
		t.Errorf("closing a closed session again: %v", err)
	}
}

// Open is the line a person runs to attach to a session on its host: ssh
// with a terminal, the host after "--" so one that begins with a dash is
// never an option, and tmux attach-session there to the exact session. It
// runs nothing, and names no line for another launcher's handle or one with
// no key or no host.
//
// What it costs when this fails: skein shows a line that attaches to
// another session, that ssh reads as its own option, or none, and a person
// cannot reach an agent on a box.
func TestOpenIsAnSSHAttachLine(t *testing.T) {
	t.Parallel()
	ran := 0
	l := &Launcher{Host: "box", Run: func(context.Context, []string) ([]byte, error) { ran++; return nil, nil }}
	h := spec.NewHandle("ssh", "builder-2", "acme_builder-2", handleState{Host: "-box"})
	cmd, ok := l.Open(h)
	if want := []string{"ssh", "-t", "--", "-box", "tmux attach-session -t '=acme_builder-2'"}; !ok || !slices.Equal(cmd.Argv, want) {
		t.Errorf("Open: %q, %v, want %q", cmd.Argv, ok, want)
	}
	for name, other := range map[string]spec.Handle{
		"tmux's handle": spec.NewHandle("tmux", "builder-2", "acme_builder-2", nil),
		"no key":        spec.NewHandle("ssh", "builder-2", "", handleState{Host: "box"}),
		"no host":       spec.NewHandle("ssh", "builder-2", "acme_builder-2", nil),
	} {
		if cmd, ok := l.Open(other); ok {
			t.Errorf("%s: Open named %q", name, cmd.Argv)
		}
	}
	if ran != 0 {
		t.Errorf("Open ran ssh %d times", ran)
	}
}
