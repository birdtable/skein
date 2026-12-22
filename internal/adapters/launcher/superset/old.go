package superset

// The terminals skein made for an agent before. When a machine restarts,
// Superset keeps their tabs, and opening one brings back the agent its own
// hook saw there, in a new terminal skein knows nothing of. Superset never
// does that for a terminal closed on purpose, so a start closes them first.

import (
	"context"
	"fmt"
	"slices"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// hookNames are what Superset's hook finds its terminal by, under both the
// names Superset goes by. An agent without them is one the hook says nothing
// of, so Superset has no session to bring back: it shows no status for it
// either.
func hookNames() []string {
	return []string{"PARADEV_PANE_ID", "PARADEV_TAB_ID", "PARADEV_TERMINAL_ID", "SUPERSET_PANE_ID", "SUPERSET_TAB_ID", "SUPERSET_TERMINAL_ID"}
}

// Left is each old terminal of agent's its last start left open, with why.
func (s *Launcher) Left(project, agent string) []string {
	v, _ := s.left.Load(spec.SessionName(project, agent))
	said, _ := v.([]string) //nolint:errcheck // none is nil
	return said
}

// closeOld closes each terminal rec says skein made for agent in ws before,
// and is those still open. One that ended is closed all the same: that is what
// keeps its tab from bringing the agent back. One that runs is no longer the
// agent's, for the caller saw no claude of the agent's as it launches: it is a
// shell someone opened in that tab. Superset can't say whether they used it,
// so it is left, and Left names it.
//
// What can't be read or closed ends the start, for a click could still run a
// second copy.
func (s *Launcher) closeOld(ctx context.Context, project, agent, ws string, rec supersetRecord) ([]string, error) {
	name := spec.SessionName(project, agent)
	s.left.Delete(name)
	old := slices.Clone(rec.Old)
	if rec.Terminal != "" {
		old = append(old, rec.Terminal)
	}
	live, err := s.running(ctx, ws)
	if err != nil && len(old) == 0 {
		return nil, nil // nothing to close: the start goes on, as tidy's reads do
	}
	if err != nil {
		return nil, fmt.Errorf("whether %s's old terminal %s still runs in Superset is unread, so nothing was started: %w", agent, old[len(old)-1], err)
	}
	var open, said []string
	for _, t := range old {
		if live[t] {
			open = append(open, t)
			said = append(said, "terminal "+t+" in Superset: something runs in it, and no claude of "+agent+"'s")
			continue
		}
		_, err := s.Run(ctx, []string{"superset", "terminals", "close", "--local", "--workspace", ws, "--terminal", t})
		if err != nil && !notFound(err) {
			return nil, fmt.Errorf("%s's old terminal %s could not be closed in Superset, so nothing was started: a click on its tab could run a second %s: %w", agent, t, agent, err)
		}
	}
	s.left.Store(name, said)
	s.tidy(ctx, ws, old, live)
	return open, nil
}
