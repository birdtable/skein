package tmux

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"

	"github.com/birdtable/skein/internal/kernel/environ"
	"github.com/birdtable/skein/internal/kernel/runcost"
	"github.com/birdtable/skein/internal/kernel/spec"
)

var _ spec.Attacher = (*Launcher)(nil)

// Back is tmux's prefix, then d, which detaches. Inside a tmux client Attach
// switches it to the session, and prefix, then L, is the session before. A
// prefix that can't be read is said as tmux's own, with that word.
func (l *Launcher) Back(ctx context.Context, _ spec.Handle) string {
	key := "d"
	if inside(ctx) {
		key = "L"
	}
	out, err := l.Run(ctx, []string{tmuxProgram, "show-options", "-gqv", "prefix"})
	if prefix := keyName(strings.TrimSpace(string(out))); err == nil && prefix != "" {
		return prefix + ", then " + key
	}
	return "tmux's prefix (ctrl+b unless you changed it), then " + key
}

// keyName is a tmux key as a person reads it: C-b is ctrl+b, M-a is alt+a.
// "" for none.
func keyName(k string) string {
	if k == "None" {
		return ""
	}
	return strings.NewReplacer("C-", "ctrl+", "M-", "alt+").Replace(k)
}

// inside is whether the person runs skein in a tmux client, which attaches to
// no second session but switches to it.
func inside(ctx context.Context) bool {
	e, err := environ.From(ctx)
	return err == nil && e.Get("TMUX") != ""
}

// Attach runs tmux at the person's terminal until they detach. It has no
// limit, since a person stays as long as they like, and ctx's end doesn't kill
// it: a killed client leaves the terminal raw. It isn't go-proc's Foreground,
// whose program is outside the terminal's foreground group on Unix, where
// reading the keyboard stops it.
func (l *Launcher) Attach(ctx context.Context, h spec.Handle, t spec.Terminal) error {
	if err := spec.CheckHandle(tmuxProgram, h); err != nil {
		return err
	}
	e, err := environ.From(ctx)
	if err != nil {
		return err
	}
	path, err := tmuxPath(e)
	if err != nil {
		return err
	}
	verb := "attach-session"
	if inside(ctx) {
		verb = "switch-client"
	}
	c := exec.CommandContext(context.WithoutCancel(ctx), path, verb, "-t", exact(h.Key)) //nolint:forbidigo,gosec // cli.process.1: tmux alone, by the path tmuxPath found, in the terminal's own process group, which the runner leaves
	c.Dir, c.Env = e.Dir(), environLess(e, nil)
	c.Stdin, c.Stdout, c.Stderr = t.In, t.Out, t.Err
	defer runcost.Trace("tmux " + verb)()
	runcost.Started(runcost.Name(tmuxProgram, verb))
	var ee *exec.ExitError
	switch err := c.Run(); {
	case errors.As(err, &ee):
		return fmt.Errorf("tmux %s exited %d", verb, ee.ExitCode())
	case err != nil:
		return fmt.Errorf("tmux %s: %w", verb, err)
	}
	return nil
}
