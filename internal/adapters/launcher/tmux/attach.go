package tmux

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"slices"
	"strings"

	"github.com/birdtable/skein/internal/kernel/environ"
	"github.com/birdtable/skein/internal/kernel/runcost"
	"github.com/birdtable/skein/internal/kernel/spec"
)

var _ spec.Attacher = (*Launcher)(nil)

// Back is tmux's prefix, then d, which detaches. Inside a tmux client Attach
// switches it to the session, and the key is the one that goes back to the
// session before. A prefix that can't be read is said as tmux's own, with that
// word.
func (l *Launcher) Back(ctx context.Context, _ spec.Handle) string {
	key := "d"
	if inside(ctx) {
		key = l.lastKey(ctx)
	}
	out, err := l.Run(ctx, []string{tmuxProgram, "show-options", "-gqv", "prefix"})
	if prefix := keyName(strings.TrimSpace(string(out))); err == nil && prefix != "" {
		return prefix + ", then " + key
	}
	return "tmux's prefix (ctrl+b unless you changed it), then " + key
}

// lastKey is the key that, after the prefix, takes a tmux client back: the one
// bound to switch-client -l, L in tmux. A tmux that binds none to it, as psmux,
// has s, which lists the sessions. Keys that can't be read are said as tmux's
// own.
func (l *Launcher) lastKey(ctx context.Context) string {
	out, err := l.Run(ctx, []string{tmuxProgram, "list-keys", "-T", "prefix"})
	if err != nil || strings.TrimSpace(string(out)) == "" {
		return "L"
	}
	for line := range strings.SplitSeq(string(out), "\n") {
		f := strings.Fields(line)
		if i := slices.Index(f, "prefix"); i >= 0 && len(f) == i+4 && f[i+2] == "switch-client" && f[i+3] == "-l" {
			return keyName(f[i+1])
		}
	}
	return "s"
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
	args := []string{verb, "-t", exact(h.Key)}
	// An attach covers what was said before it at once, so the client is
	// given the way back in the session's status line, in the same call.
	if verb == "attach-session" && l.chains(ctx) {
		args = append(append(args, ";"), l.wayBack(ctx, h)...)
	}
	c := exec.CommandContext(context.WithoutCancel(ctx), path, args...) //nolint:forbidigo,gosec // cli.process.1: tmux alone, by the path tmuxPath found, in the terminal's own process group, which the runner leaves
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
	if verb == "switch-client" {
		// What was said before the switch is covered at once, so the way back
		// is said again in the session's status line. A tmux that can't show it
		// has still switched.
		_, _ = l.Run(ctx, append([]string{tmuxProgram}, l.wayBack(ctx, h)...)) //nolint:errcheck // the switch stands
	}
	return nil
}

// wayBack is the tmux command that shows the keys that go back, for 10
// seconds, in the status line of the client that runs it.
func (l *Launcher) wayBack(ctx context.Context, h spec.Handle) []string {
	return []string{"display-message", "-d", "10000", l.Back(ctx, h) + " goes back"}
}

// chains is whether this tmux takes a second command after ";" in one call.
// Only tmux itself is known to: psmux, which says "tmux v3.4.0", is not tried,
// since a refused line would refuse the attach with it.
func (l *Launcher) chains(ctx context.Context) bool {
	out, err := l.Run(ctx, []string{tmuxProgram, "-V"})
	said := string(out)
	return err == nil && strings.HasPrefix(said, "tmux ") && !strings.HasPrefix(said, "tmux v")
}
