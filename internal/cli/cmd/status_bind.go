package cmd

import (
	"context"

	"github.com/birdtable/skein/internal/adapters/proc"
	"github.com/birdtable/skein/internal/app/bound"
	"github.com/birdtable/skein/internal/app/observe"
	observed "github.com/birdtable/skein/internal/app/observe/contract"
	"github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// projectFolders are where f's sessions work: its home, where its main
// clones and agents' folders are, and every agent's own folder, which may
// be outside it (adopt --dir). A record whose folder can't be read is
// counted here, never hidden (R5).
func projectFolders(d paths.Dirs, f *roster.Formation) []string {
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

// GitRead reads a repository's root, where trust is keyed; cmd/skein wires it (#771).
var GitRead spec.Git

// untrusted is the root of dir's repository where every config home was read and none trusts
// it, "" otherwise: an agent started there sits at Claude's trust dialog. A seam.
var untrusted = func(ctx context.Context, d paths.Dirs, dir string) string { //nolint:gochecknoglobals // test seam: a test puts its own in its place
	_, homes, _, err := machineHomesIn(ctx, d)
	if err != nil {
		return ""
	}
	return spec.Wired.Runtime("").Trust.Untrusted(ctx, GitRead, homes, dir)
}

// candidates are f's agents as state.Match takes them, each with its folder
// and binding, and the agents whose binding could not be read, with why.
func candidates(ctx context.Context, d paths.Dirs, f *roster.Formation) ([]contract.Candidate, map[string]string) {
	cands, errs := observe.Candidates(bound.Cached(ctx, d, f.Project), bound.Read, d, f.Project, rosterMembers(d, f))
	unbound := make(map[string]string, len(errs))
	for a, err := range errs {
		unbound[a] = err.Error()
	}
	return cands, unbound
}

// rosterMembers are f's agents, each with its folder where it has one.
func rosterMembers(d paths.Dirs, f *roster.Formation) []observed.Member {
	members := make([]observed.Member, 0, len(f.Agents))
	for _, a := range f.Agents {
		m := observed.Member{Name: a.Name}
		if dir, err := f.AgentDir(d, a); err == nil {
			m.Dir = dir
		}
		members = append(members, m)
	}
	return members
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
