package watch

import (
	"context"
	"errors"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// standinForge is a forge whose Pulls answers pulls by repo, or err; it
// answers nothing else.
type standinForge struct {
	pulls map[string][]spec.Pull
	err   error
	asked []string
	// runs are the repo's runs Runs answers from, those created since the
	// time it is asked for, and runErr what it fails with; sinces are the
	// times it was asked for, one a read.
	runs   []spec.CIRun
	runErr error
	sinces []time.Time
}

func (f *standinForge) Pulls(_ context.Context, repo string) ([]spec.Pull, error) {
	f.asked = append(f.asked, repo)
	if f.err != nil {
		return nil, f.err
	}
	return f.pulls[repo], nil
}
func (*standinForge) State(context.Context, string) (string, error) { return "", spec.ErrNotBuilt }
func (*standinForge) DefaultBranch(context.Context, string) (string, error) {
	return "", spec.ErrNotBuilt
}
func (*standinForge) Protection(context.Context, string, string) (spec.Protection, error) {
	return spec.Protection{}, spec.ErrNotBuilt
}
func (*standinForge) Reviews(context.Context, string) ([]spec.Review, error) {
	return nil, spec.ErrNotBuilt
}
func (*standinForge) RunLog(context.Context, string, string, string) (spec.RunLogFile, error) {
	return spec.RunLogFile{}, spec.ErrNotBuilt
}
func (*standinForge) PutRunLog(context.Context, spec.RunLogPut) (string, error) {
	return "", spec.ErrNotBuilt
}
func (f *standinForge) Runs(_ context.Context, _ string, since time.Time) ([]spec.CIRun, error) {
	f.sinces = append(f.sinces, since)
	if f.runErr != nil {
		return nil, f.runErr
	}
	var out []spec.CIRun
	for _, r := range f.runs {
		if !r.Created.Before(since) {
			out = append(out, r)
		}
	}
	return out, nil
}
func (*standinForge) Run(context.Context, string, string) (spec.CIRun, error) {
	return spec.CIRun{}, spec.ErrNotBuilt
}
func (*standinForge) Checks(context.Context, string, string) ([]spec.Check, error) {
	return nil, spec.ErrNotBuilt
}

// statusGit is a git whose Status answers by folder, and fails for any other.
type statusGit struct {
	spec.Git
	at map[string]spec.Worktree
}

func (g statusGit) Status(_ context.Context, dir string) (spec.Worktree, error) {
	if w, ok := g.at[dir]; ok {
		return w, nil
	}
	return spec.Worktree{}, errors.New("not a worktree")
}
