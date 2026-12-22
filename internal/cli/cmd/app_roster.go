package cmd

// The Start screen's read: one fleet's declared agents, where each stands
// and who it reports to, and the fleet's cap, through Skein Web's reader.

import (
	"context"
	"time"

	"github.com/birdtable/skein/internal/app/observe"
	api "github.com/birdtable/skein/internal/app/query/shape"
	"github.com/birdtable/skein/internal/surfaces/tui"
	"github.com/birdtable/skein/internal/view/read"
)

// reader is Skein Web's reader, made once, or why it could not be.
func (s *appSource) reader() (*read.Reader, error) {
	s.once.Do(func() {
		cfg, err := machineReaderConfig(s.d)
		if err != nil {
			s.rdErr = err
			return
		}
		cfg.Observe, cfg.Projects = observe.Port{}, s.projects
		s.rd = read.New(cfg)
	})
	return s.rd, s.rdErr
}

// roster is fleet's agents as the Start screen reads them, or why they could
// not be read. The cap is the roster's own, 0 where it was not read.
func (s *appSource) roster(ctx context.Context, fleet string) tui.Roster {
	r := tui.Roster{Fleet: fleet}
	rd, err := s.reader()
	if err != nil {
		r.Why = err.Error()
		return r
	}
	snap, err := rd.Snapshot(ctx, fleet, time.Time{})
	if err != nil {
		r.Why = err.Error()
		return r
	}
	if projects, err := s.projects(); err == nil { //nolint:contextcheck // the registry bounds its own wait on the Engine
		for _, p := range projects {
			if p.Name == fleet && p.Formation != nil {
				r.Cap = p.Formation.Cap
			}
		}
	}
	for _, a := range snap.Agents {
		if a.Kind == "declared" {
			r.Members = append(r.Members, memberOf(a))
		}
	}
	r.Read = true
	return r
}

// memberOf is a as the Start screen reads it.
func memberOf(a api.Agent) tui.Member {
	m := tui.Member{Name: a.Name, Lead: a.Lead(), Status: statuses[a.Standing()], OnDemand: a.Desired == "on demand"}
	if a.Last != nil {
		t := a.Last.Since
		m.Last = &t
	}
	return m
}

// statuses is each standing as the Start screen names it.
var statuses = map[api.Standing]tui.Status{ //nolint:gochecknoglobals // a fixed table, read by memberOf
	api.StandingUnread: tui.StatusUnread, api.StandingRunning: tui.StatusRunning, api.StandingDown: tui.StatusDown,
	api.StandingOff: tui.StatusOff, api.StandingHeld: tui.StatusHeld, api.StandingQueued: tui.StatusQueued,
}
