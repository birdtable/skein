package tmux

import (
	"context"
	"maps"
	"slices"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/step"
)

var _ spec.Besider = (*Launcher)(nil)

// Beside is tmux new-window, detached, in h's session, in dir and with env:
// a window is no session, so no listing counts it, and the session's own
// pane, the one State reads, is left as it is. The window's umask is the
// server's, so argv runs narrowed, as the session's own command does.
func (t *Launcher) Beside(ctx context.Context, h spec.Handle, dir string, env map[string]string, argv []string) error {
	return step.Act(ctx, func(ctx context.Context) error { return t.beside(ctx, h, dir, env, argv) })
}

func (t *Launcher) beside(ctx context.Context, h spec.Handle, dir string, env map[string]string, argv []string) error {
	if err := spec.CheckHandle(t.Name(), h); err != nil {
		return err
	}
	a := []string{"tmux", "new-window", "-d", "-t", pane(h.Key)}
	if dir != "" {
		a = append(a, "-c", dir)
	}
	for _, k := range slices.Sorted(maps.Keys(env)) {
		a = append(a, "-e", k+"="+env[k])
	}
	_, err := t.Run(ctx, append(append(a, "--"), spec.Narrowed(argv)...))
	return err
}
