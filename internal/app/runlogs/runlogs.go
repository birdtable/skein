// Package runlogs reads the run logs a roster names: it hands facts/runlog
// the places, the tiers and the e2e agents as values, and opens each place in
// the roster's clone of its repo.
package runlogs

import (
	"context"
	"time"

	"github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/facts/runlog"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// Open opens the run logs at r, one of f's: the project's [runs] or a team's
// (Formation.RunsFor, RunLogs).
type Open = func(f *roster.Formation, r roster.Runs) (spec.RunSource, error)

// SourceWith opens run logs read through remote, from the clone d places.
func SourceWith(d paths.Dirs, remote spec.Git) Open {
	return func(f *roster.Formation, r roster.Runs) (spec.RunSource, error) {
		clone, err := f.CloneDir(d, r.Repo)
		if err != nil {
			return nil, err
		}
		return runlog.Git{Clone: clone, Repo: r.Repo, Dir: r.Folder(), Remote: remote}, nil
	}
}

// ReadAll is runlog.ReadAll of every place f names.
func ReadAll(ctx context.Context, f *roster.Formation, since time.Time, open Open) (map[string]string, []string) {
	return runlog.ReadAll(ctx, of(f), since, at(f, open))
}

// Proofs is runlog.Proofs by f's tiers and its e2e agents.
func Proofs(ctx context.Context, f *roster.Formation, since time.Time, open Open) (proof func(tree string) (runlog.Verdict, bool), errs []string) {
	return runlog.Proofs(ctx, of(f), since, at(f, open))
}

// ProofOf is runlog.ProofOf by f's tiers and its e2e agents.
func ProofOf(ctx context.Context, f *roster.Formation, tree string, since time.Time, open Open, commitTree func(ctx context.Context, sha string) (string, error)) (v runlog.Verdict, ok bool, refused string, errs []string) {
	return runlog.ProofOf(ctx, of(f), tree, since, at(f, open), commitTree)
}

// of is what f says of its run logs.
func of(f *roster.Formation) runlog.Logs {
	l := runlog.Logs{Roster: f.Name(), Tiers: f.ProofTiers()}
	for _, p := range f.RunLogs() {
		l.Places = append(l.Places, runlog.Place{Repo: p.Repo, Dir: p.Dir, Project: p.Project})
	}
	for _, a := range f.Agents {
		if a.Role == "e2e" {
			l.E2E = append(l.E2E, a.Name)
		}
	}
	return l
}

// at is open for f, by the place.
func at(f *roster.Formation, open Open) func(runlog.Place) (spec.RunSource, error) {
	return func(p runlog.Place) (spec.RunSource, error) { return open(f, roster.Runs{Repo: p.Repo, Dir: p.Dir}) }
}
