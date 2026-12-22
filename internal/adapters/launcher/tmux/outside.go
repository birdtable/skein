package tmux

import (
	"context"
	"fmt"
	"strings"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// Outside is every tmux session without both skein labels, whatever its name
// looks like: a session is skein's by @skein-project and @skein-agent, never
// by a name prefix (R2). Another project's labelled session is skein's and
// not listed. It only reads: nothing here closes, sends to or resumes one.
// No server running is no sessions; a tmux that could not be asked, or a
// line it printed that is not a session, is unread and no list (R5).
func (t *Launcher) Outside(ctx context.Context, _ string) ([]spec.Outside, error) {
	if t.Run == nil {
		return nil, spec.OutsideUnread(t.Name()) // no way to ask tmux
	}
	out, err := t.Run(ctx, []string{"tmux", "list-sessions", "-F", "#{session_name}\t#{@skein-project}\t#{@skein-agent}"})
	if err != nil {
		if exitCode(err) > 0 {
			return nil, nil // no tmux server running: no sessions
		}
		return nil, fmt.Errorf("%w: %w", spec.OutsideUnread(t.Name()), err)
	}
	var outs []spec.Outside
	for _, line := range strings.Split(strings.TrimRight(string(out), "\n"), "\n") {
		if line == "" {
			continue
		}
		// psmux prints a session with no label as its name alone, without
		// the empty fields' tabs: fewer fields are labels not set.
		f := append(strings.Split(line, "\t"), "", "")[:3]
		if strings.Count(line, "\t") > 2 || f[0] == "" {
			return nil, fmt.Errorf("%w: tmux listed %q", spec.OutsideUnread(t.Name()), line)
		}
		if f[1] == "" || f[2] == "" {
			outs = append(outs, spec.Outside{Launcher: t.Name(), Key: f[0], Name: f[0]})
		}
	}
	return outs, nil
}
