package superset

// The terminals skein made for an agent before. When a machine restarts,
// Superset keeps their tabs, and opening one brings back the agent its own
// hook saw there, in a new terminal skein knows nothing of, or else a plain
// shell under the old terminal's id, which is the person's. So one is closed
// only while Superset lists it as ended, and any other is left and named.

import (
	"context"
	"fmt"
	"slices"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// hookNames are what Superset's hook finds its terminal by, under both the
// names Superset goes by. An agent never has them: its hook is told its
// terminal by the launcher's own (status.go).
func hookNames() []string {
	return []string{"PARADEV_PANE_ID", "PARADEV_TAB_ID", "PARADEV_TERMINAL_ID", "SUPERSET_PANE_ID", "SUPERSET_TAB_ID", "SUPERSET_TERMINAL_ID"}
}

// Left is each old terminal of agent's its last start left open, with why.
func (s *Launcher) Left(project, agent string) []string {
	v, _ := s.left.Load(spec.SessionName(project, agent))
	said, _ := v.([]string) //nolint:errcheck // none is nil
	return said
}

// A leftOpen is an old terminal of an agent's that a start did not close, why,
// and whether Superset leaves it out of its list.
type leftOpen struct {
	term, why string
	unlisted  bool
}

// closeOld closes each terminal rec says skein made for agent in ws before
// that Superset lists as ended, asked again right before the close, and is
// those left. One that runs is a shell someone opened in that tab, for the
// caller saw no claude of the agent's as it launches; one the list leaves out,
// or that can't be read or closed, may be. An agent is not brought back in
// one, so the start goes on.
//
// One skein closed itself is forgotten, and so is one the list leaves out
// that no tab shows: there is nothing to open.
func (s *Launcher) closeOld(ctx context.Context, project, agent, ws string, rec supersetRecord) []leftOpen {
	s.left.Delete(spec.SessionName(project, agent))
	old := slices.Clone(rec.Old)
	if rec.Terminal != "" && rec.Terminal != rec.Closed {
		old = append(old, rec.Terminal)
	}
	if rec.Workspace != ws {
		return nil
	}
	ts, err := s.terminals(ctx, ws)
	ps, perr := s.panes(ctx, ws)
	var left []leftOpen
	var closed []string
	for _, t := range old {
		at := within(ts, t)
		if err == nil && at == unlisted && perr == nil && paneOf(ps, t) == "" {
			continue
		}
		if why := s.closeEnded(ctx, ws, agent, t, at, err); why != "" {
			left = append(left, leftOpen{t, why, err == nil && at == unlisted})
			continue
		}
		closed = append(closed, t)
	}
	if err == nil {
		s.tidy(ctx, ws, closed)
	}
	return left
}

// paneOf is the pane that shows term, "" for none.
func paneOf(ps []deskPane, term string) string {
	for _, p := range ps {
		if p.Terminal == term {
			return p.ID
		}
	}
	return ""
}

// putAway takes the tab of each terminal Superset left out of its list off the
// desktop, once a tab shows the agent's new terminal now: a click there opens
// a shell that doesn't say whose it was. It ends nothing, for a shell that
// runs there goes on with no tab. Left then says of each terminal left what
// it is, or how to open it again.
func (s *Launcher) putAway(ctx context.Context, project, agent, ws, now string, left []leftOpen) {
	var ps []deskPane
	if slices.ContainsFunc(left, func(l leftOpen) bool { return l.unlisted }) {
		ps, _ = s.panes(ctx, ws) //nolint:errcheck // unread shows no tab, and each stays
	}
	shown := paneOf(ps, now) != ""
	var said []string
	for _, l := range left {
		why := l.why
		if pane := paneOf(ps, l.term); shown && l.unlisted && pane != "" {
			if _, err := s.Run(ctx, []string{"superset", "panes", "close", "--workspace", ws, "--pane", pane, "--keep-terminal"}); err == nil {
				why = "its tab is put away and nothing in it was ended; superset panes new-tab --workspace " + ws + " --terminal " + l.term + " opens it again"
			}
		}
		said = append(said, "terminal "+l.term+" in Superset: "+why)
	}
	s.left.Store(spec.SessionName(project, agent), said)
}

// closeEnded closes terminal t of ws where Superset lists it as ended, and is
// why it was left, "" once closed. at and err are what an earlier list said.
func (s *Launcher) closeEnded(ctx context.Context, ws, agent, t string, at listing, err error) string {
	if err == nil && at == exited {
		var ts []session
		ts, err = s.terminals(ctx, ws)
		at = within(ts, t)
	}
	switch {
	case err != nil:
		return "whether it runs could not be read"
	case at == runs:
		return "something runs in it, and no claude of " + agent + "'s"
	case at == unlisted:
		return "Superset doesn't list it, so whether something runs in it is unread"
	}
	if _, err := s.Run(ctx, []string{"superset", "terminals", "close", "--local", "--workspace", ws, "--terminal", t}); err != nil && !notFound(err) {
		return "it ended, and Superset did not close it"
	}
	return ""
}

// A listing is what a terminals list says of one terminal.
type listing int

const (
	unlisted listing = iota
	runs
	exited
)

func within(ts []session, term string) listing {
	for _, t := range ts {
		switch {
		case t.TerminalID != term:
		case t.Exited:
			return exited
		default:
			return runs
		}
	}
	return unlisted
}

// notOurs is whether h's terminal, which its record says ended, may be a
// person's now: a round closes a dead agent before it starts it again, and
// the tab may hold a shell since. It is the agent's while Superset lists it
// as ended, or while skein's own reading says the agent runs: Superset 1.40.0
// left a running session out of its list. That reading unread is an error,
// for a close that left an agent running would say it had stopped.
func (s *Launcher) notOurs(ctx context.Context, h spec.Handle, st supersetState) (bool, error) {
	if st.Project == "" {
		return false, nil
	}
	r, err := s.readRecord(st.Project, h.Agent)
	if err != nil || r.Workspace != h.Key || r.Ended == nil || r.Ended.Terminal != st.Terminal {
		return false, nil //nolint:nilerr // nothing says it ended: a close of a session that runs
	}
	if ts, err := s.terminals(ctx, h.Key); err == nil && within(ts, st.Terminal) == exited {
		return false, nil
	}
	if s.Alive == nil {
		return true, nil
	}
	runs, unread := s.Alive(ctx, h.Agent, r.Dir)
	if unread != "" {
		return true, fmt.Errorf("%s's terminal %s ended by an earlier reading, and whether %s runs in it now could not be read (%s), so it was not closed", h.Agent, st.Terminal, h.Agent, unread)
	}
	return !runs, nil
}

// keepClosed keeps on h's record that skein closed its terminal, so the next
// start doesn't name it. A write that fails is left: it is named once.
func (s *Launcher) keepClosed(h spec.Handle, st supersetState) {
	if st.Project == "" {
		return
	}
	r, err := s.readRecord(st.Project, h.Agent)
	if err != nil || r.Workspace != h.Key || r.Terminal != st.Terminal {
		return
	}
	r.Closed = st.Terminal
	_ = s.writeRecord(st.Project, h.Agent, r) //nolint:errcheck // a lost write names a closed terminal once
}
