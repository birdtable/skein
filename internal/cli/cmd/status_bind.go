package cmd

import (
	"context"

	"github.com/birdtable/skein/internal/adapters/proc"
	"github.com/birdtable/skein/internal/app/bound"
	"github.com/birdtable/skein/internal/app/observe"
	"github.com/birdtable/skein/internal/domain/state"
	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// projectFolders are where f's sessions work: its home, where its main
// clones and agents' folders are, and every agent's own folder, which may
// be outside it (adopt --dir). A record whose folder can't be read is
// counted here, never hidden (R5).
func projectFolders(d paths.Dirs, f *formation.Formation) []string {
	var dirs []string
	if home, err := f.HomeDir(d); err == nil {
		dirs = append(dirs, home)
	}
	for _, a := range f.Agents {
		if dir, err := f.AgentDir(d, a); err == nil {
			dirs = append(dirs, dir)
		}
	}
	return dirs
}

// dirOf is agent's folder among cands, "" when it has none.
func dirOf(cands []state.Candidate, agent string) string {
	for _, c := range cands {
		if c.Agent == agent {
			return c.Dir
		}
	}
	return ""
}

// GitRead reads a repository's root, where trust is keyed; cmd/skein wires it (#771).
var GitRead spec.Git

// untrusted is the root of dir's repository where every config home was read and none trusts
// it, "" otherwise: an agent started there sits at Claude's trust dialog. A seam.
var untrusted = func(d paths.Dirs, dir string) string { //nolint:gochecknoglobals // test seam: a test puts its own in its place
	_, homes, _, err := machineHomes(d)
	if err != nil {
		return ""
	}
	return spec.Wired.Runtime("").Trust.Untrusted(context.Background(), GitRead, homes, dir)
}

// boundTo is agent's binding among cands, nil for none.
func boundTo(cands []state.Candidate, agent string) *bound.Binding {
	for _, c := range cands {
		if c.Agent == agent {
			return c.Binding
		}
	}
	return nil
}

// candidates are f's agents as state.Match takes them, each with its folder
// and binding, and the agents whose binding could not be read, with why.
func candidates(d paths.Dirs, f *formation.Formation) ([]state.Candidate, map[string]string) {
	members := make([]observe.Member, 0, len(f.Agents))
	for _, a := range f.Agents {
		m := observe.Member{Name: a.Name}
		if dir, err := f.AgentDir(d, a); err == nil {
			m.Dir = dir
		}
		members = append(members, m)
	}
	cands, errs := observe.Candidates(bound.Read, d, f.Project, members)
	unbound := make(map[string]string, len(errs))
	for a, err := range errs {
		unbound[a] = err.Error()
	}
	return cands, unbound
}

func shortHash(h string) string {
	if len(h) > 7 {
		return h[:7]
	}
	return h
}

// liveness is the process table's word on a record's pid; a variable so
// a test hands it the fixtures' table.
var liveness spec.Liveness = proc.Alive

// sessions is every session in homes, read through observe.
func sessions(ctx context.Context, homes []spec.Home) spec.SessionListing {
	o, unread := observe.Machine(ctx, sourcesOf(homes))
	return spec.SessionListing{Reads: o.Reads, Unread: unread, NoList: o.NoList}
}
