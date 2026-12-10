package cmd

// The app's reading of what runs in each fleet and what needs a person,
// through Skein Web's own reader, which prints nothing.

import (
	"cmp"
	"context"
	"time"

	"github.com/birdtable/skein/internal/app/observe"
	"github.com/birdtable/skein/internal/surfaces/tui"
	"github.com/birdtable/skein/internal/view/read"
)

// count fills each fleet's counts from the view's home, or says why not.
func (s *appSource) count(ctx context.Context, w *tui.World) {
	s.once.Do(func() {
		cfg, err := machineReaderConfig(s.d)
		if err != nil {
			s.rdErr = err
			return
		}
		cfg.Observe, cfg.Projects = observe.Port{}, s.projects
		s.rd = read.New(cfg)
	})
	if s.rdErr != nil {
		for i := range w.Fleets {
			w.Fleets[i].Why = s.rdErr.Error()
		}
		return
	}
	h, err := s.rd.Home(ctx)
	if err != nil {
		for i := range w.Fleets {
			w.Fleets[i].Why = err.Error()
		}
		return
	}
	w.At = h.At
	for _, n := range h.NeedsYou {
		w.Needs = append(w.Needs, needOf(n.Project, cmp.Or(n.Agent, n.Title), cmp.Or(n.What, n.Headline), n.Since))
	}
	tui.SortNeeds(w.Needs)
	for _, p := range h.Projects {
		for i := range w.Fleets {
			if w.Fleets[i].Name == p.Name {
				f := &w.Fleets[i]
				f.Agents, f.Running, f.NeedsYou, f.Down, f.Read = p.Total, p.Running, p.NeedsYou, p.Failed, true
			}
		}
	}
}

// needOf is one need as the app lists it: a need of no fleet is the machine's.
func needOf(fleet, agent, reason string, since *time.Time) tui.Need {
	return tui.Need{Fleet: cmp.Or(fleet, "this Mac"), Agent: agent, Reason: reason, Since: since}
}
