package cmd

// The Start screen's read: one fleet's declared agents, where each stands
// and who it reports to, and the fleet's cap, through Skein Web's reader.

import (
	"context"
	"time"

	"github.com/birdtable/skein/internal/app/observe"
	api "github.com/birdtable/skein/internal/app/query/shape"
	"github.com/birdtable/skein/internal/app/statusread"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/spec"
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
	if projects, err := s.projects(); err == nil {
		for _, p := range projects {
			if p.Name == fleet && p.Formation != nil {
				r.Cap = p.Formation.Cap
			}
		}
	}
	starts := s.starts(fleet)
	for _, a := range snap.Agents {
		if a.Kind == declaredKind {
			r.Members = append(r.Members, memberOf(a, statusread.LastStart(starts, a.Name)))
		}
	}
	s.ended(ctx, &r)
	r.Read = true
	return r
}

// ended puts in r when each agent that is down or off came to be so, by the
// Engine's rows: unread, each stays nil (R5).
func (s *appSource) ended(ctx context.Context, r *tui.Roster) {
	if EngineReads == nil {
		return
	}
	rows, err := EngineReads(s.d.State).AgentStates(ctx, r.Fleet)
	if err != nil {
		return
	}
	endedAt(r.Members, rows)
}

// endedAt is ended over rows. A row that says its agent runs is older than the
// reading, or newer, and says nothing of when it ended.
func endedAt(ms []tui.Member, rows []spec.AgentState) {
	for i, m := range ms {
		for _, row := range rows {
			if row.Agent == m.Name && row.State != spec.AgentRunning && !row.Since.IsZero() && (m.Status == tui.StatusDown || m.Status == tui.StatusOff) {
				ms[i].Ended = &row.Since
			}
		}
	}
}

// starts is fleet's ledger lines of a start, none where the ledger could not
// be read: no agent then reads as the last started.
func (s *appSource) starts(fleet string) []ledger.Line {
	lines, _, err := ledger.ReadPick(s.d, fleet, spec.LedgerPick{Actions: []string{ledger.Started, ledger.Resumed, ledger.Adopted}})
	if err != nil {
		return nil
	}
	return lines
}

// memberOf is a as the Start screen reads it, last started at started, the
// zero time where no start of it was read.
func memberOf(a api.Agent, started time.Time) tui.Member {
	m := tui.Member{Name: a.Name, Lead: a.Lead(), Status: statuses[a.Standing()], OnDemand: a.Desired == "on demand"}
	if a.Last != nil {
		t := a.Last.Since
		m.Last = &t
	}
	if !started.IsZero() {
		m.Started = &started
	}
	return m
}

// statuses is each standing as the Start screen names it.
var statuses = map[api.Standing]tui.Status{ //nolint:gochecknoglobals // a fixed table, read by memberOf
	api.StandingUnread: tui.StatusUnread, api.StandingRunning: tui.StatusRunning, api.StandingDown: tui.StatusDown,
	api.StandingOff: tui.StatusOff, api.StandingHeld: tui.StatusHeld, api.StandingQueued: tui.StatusQueued,
}
