package ssh

// What reaches a session skein started on another machine: a close only of
// a settled session with skein's labels there (R2, R3), typing into its
// pane, and the line a person runs to attach to it. A machine that hosts
// agents closes its own sessions through its own Engine; this is the way to
// reach one by ssh.

import (
	"context"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/step"
)

// Close is kill-session on h's host, after has-session, so a closed session
// closes again without an error.
func (l *Launcher) Close(ctx context.Context, h spec.Handle, _ time.Duration) error {
	host, err := l.hostOf(h)
	if err != nil {
		return err
	}
	if _, err := l.tmux(ctx, host, "has-session", "-t", exact(h.Key)); err != nil {
		if exitCode(err) > 0 {
			return nil
		}
		return err
	}
	_, err = l.tmux(ctx, host, "kill-session", "-t", exact(h.Key))
	return err
}

// CloseSettled is Close after R3's check, and never of a session without
// skein's labels on h's host (R2); an unreachable host closes nothing.
func (l *Launcher) CloseSettled(ctx context.Context, h spec.Handle, grace time.Duration, s spec.Settled) error {
	if err := s.Check(); err != nil {
		return err
	}
	host, err := l.hostOf(h)
	if err != nil {
		return err
	}
	outs, err := l.outside(ctx, host)
	if err != nil {
		return err
	}
	if err := spec.RefuseOutside(outs, h); err != nil {
		return err
	}
	return spec.CloseSettledOf(ctx, l, h, grace, s)
}

// Send types text literally into h's pane and presses Enter.
func (l *Launcher) Send(ctx context.Context, h spec.Handle, text string) error {
	host, err := l.hostOf(h)
	if err != nil {
		return err
	}
	if _, err := l.tmux(ctx, host, "send-keys", "-t", pane(h.Key), "-l", text); err != nil {
		return err
	}
	_, err = l.tmux(ctx, host, "send-keys", "-t", pane(h.Key), "Enter")
	return err
}

// Screen is the text h's pane shows, as capture-pane prints it.
func (l *Launcher) Screen(ctx context.Context, h spec.Handle) (string, error) {
	host, err := l.hostOf(h)
	if err != nil {
		return "", err
	}
	out, err := l.tmux(ctx, host, "capture-pane", "-p", "-t", pane(h.Key))
	return string(out), err
}

// PressEnter presses Enter in h's pane.
func (l *Launcher) PressEnter(ctx context.Context, h spec.Handle) error {
	return step.Act(ctx, func(ctx context.Context) error { return l.pressEnter(ctx, h) })
}

func (l *Launcher) pressEnter(ctx context.Context, h spec.Handle) error {
	host, err := l.hostOf(h)
	if err != nil {
		return err
	}
	_, err = l.tmux(ctx, host, "send-keys", "-t", pane(h.Key), "Enter")
	return err
}

// Open is the line a person runs to reach h: ssh with a terminal to its host,
// and tmux attach-session there. It runs nothing, and is false for another
// launcher's handle or one with no key or host.
func (l *Launcher) Open(h spec.Handle) (spec.Command, bool) {
	if h.Launcher != l.Name() || h.Key == "" {
		return spec.Command{}, false
	}
	host, err := l.hostOf(h)
	if err != nil {
		return spec.Command{}, false
	}
	return spec.Command{Argv: []string{sshProgram, "-t", "--", host, Line([]string{"tmux", "attach-session", "-t", exact(h.Key)})}}, true
}
