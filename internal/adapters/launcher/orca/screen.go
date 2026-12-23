package orca

// What a relink needs: the pane as Orca renders it, and an Enter in it.

import (
	"context"
	"fmt"
	"strings"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// held is h's terminal, once every mark agrees: nothing is read from or
// typed into one that is closed, a person's or unread.
func (l *Launcher) held(ctx context.Context, h spec.Handle) (string, error) {
	s, err := l.ours(h)
	if err != nil {
		return "", err
	}
	switch hold, err := l.holds(ctx, s.Project, h.Agent, s.marks); {
	case err != nil:
		return "", err
	case hold != spec.HoldHeld:
		return "", fmt.Errorf("%s's terminal %s is closed", h.Agent, s.Handle)
	}
	return s.Handle, nil
}

// enter runs a terminal send to handle that ends in Enter, text before it
// when args carries any.
func (l *Launcher) enter(ctx context.Context, h spec.Handle, handle string, args ...string) error {
	var r struct {
		Send struct {
			Accepted bool `json:"accepted"`
		} `json:"send"`
	}
	if err := l.ask(ctx, &r, append(append([]string{"terminal", "send", "--terminal", handle}, args...), "--enter")...); err != nil {
		return err
	}
	if !r.Send.Accepted {
		return fmt.Errorf("orca did not take what was sent to %s's terminal %s", h.Agent, handle)
	}
	return nil
}

// Screen is what h's pane shows. Orca's scrollback, which it returns where it
// can render no screen, is an error: a dialog long answered still reads there.
func (l *Launcher) Screen(ctx context.Context, h spec.Handle) (string, error) {
	handle, err := l.held(ctx, h)
	if err != nil {
		return "", err
	}
	var r struct {
		Terminal *struct {
			Handle string   `json:"handle"`
			Source string   `json:"source"`
			Tail   []string `json:"tail"`
		} `json:"terminal"`
	}
	if err := l.ask(ctx, &r, "terminal", "read", "--terminal", handle, "--screen"); err != nil {
		return "", err
	}
	switch t := r.Terminal; {
	case t == nil || t.Handle != handle:
		return "", fmt.Errorf("orca terminal read answered for another terminal than %s", handle)
	case t.Source != "screen":
		return "", fmt.Errorf("orca could not render %s's terminal %s, so what it shows is unread", h.Agent, handle)
	default:
		return strings.Join(t.Tail, "\n"), nil
	}
}

// PressEnter presses Enter in h's pane.
func (l *Launcher) PressEnter(ctx context.Context, h spec.Handle) error {
	handle, err := l.held(ctx, h)
	if err != nil {
		return err
	}
	return l.enter(ctx, h, handle)
}
