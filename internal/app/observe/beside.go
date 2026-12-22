package observe

import (
	"slices"

	"github.com/birdtable/skein/internal/domain/state"
	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// A Beside is a session not an agent's own that works in the agent's folder
// or below it.
type Beside struct {
	Session spec.Session
	// Runs is Yes, or Unread for one whose process could not be told.
	Runs spec.Tri
}

// BesideIn are the sessions among reads that run, or may, in agent's folder or
// below it and are not agent's own: what deletes the folder's files would take
// them from under one, and a start works beside it. One whose folder can't be
// told is among them (R5), and a reading that failed is not: it is in
// Project.Unreadable, which the caller answers for. A session in the folder of
// another of cands that is in or below this one is that agent's matter, since
// an agent's folder may hold others'.
func BesideIn(agent string, reads []spec.SessionRead, cands []contract.Candidate, alive spec.Liveness) []Beside {
	dir := dirOf(cands, agent)
	if dir == "" {
		return nil
	}
	same := spec.WiredSameFolder()
	p := Match(reads, cands)
	var out []Beside
	add := func(rd spec.SessionRead, theirs func(cwd string) bool) {
		r := rd.Record
		if rd.Err != nil || (r.PID <= 0 && r.BgState != "") || !state.Within(r.Cwd, dir, same) || theirs(r.Cwd) {
			return // a finished background session has no process
		}
		if runs := Alive(rd, alive); runs != spec.No {
			out = append(out, Beside{Session: r, Runs: runs})
		}
	}
	// holds is whether other, a folder in or below dir, has cwd in it.
	holds := func(other, cwd string) bool {
		return other != "" && state.Inside(cwd, other, same) == spec.Yes && state.Inside(other, dir, same) == spec.Yes
	}
	for _, rd := range p.Unmatched {
		add(rd, func(cwd string) bool {
			return slices.ContainsFunc(cands, func(c contract.Candidate) bool {
				return c.Agent != agent && holds(c.Dir, cwd) && state.Inside(dir, c.Dir, same) == spec.No
			})
		})
	}
	for other, rds := range p.Found {
		if other == agent {
			continue
		}
		for _, rd := range rds {
			add(rd, func(cwd string) bool { return holds(dirOf(cands, other), cwd) })
		}
	}
	slices.SortFunc(out, func(a, b Beside) int { return a.Session.PID - b.Session.PID })
	return out
}

// dirOf is agent's folder among cands, "" when it has none.
func dirOf(cands []contract.Candidate, agent string) string {
	i := slices.IndexFunc(cands, func(c contract.Candidate) bool { return c.Agent == agent })
	if i < 0 {
		return ""
	}
	return cands[i].Dir
}
