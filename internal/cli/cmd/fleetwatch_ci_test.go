package cmd

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/spec/contract"
)

// pullsForge is a forge whose Pulls is one finished run on builder-2's pull
// request, or err, and counts its reads; it answers nothing else.
type pullsForge struct {
	err   error
	reads int
}

func (f *pullsForge) Pulls(_ context.Context, repo string) ([]spec.Pull, error) {
	f.reads++
	if f.err != nil {
		return nil, f.err
	}
	return []spec.Pull{{Repo: repo, Number: 63, Branch: "skein/builder-2", HeadSHA: "abc", Runs: []spec.CIRun{
		{ID: "101", SHA: "abc", Status: "completed", Conclusion: "success", Ended: time.Now().Add(-time.Minute), Jobs: []spec.Check{{Name: "test", State: "success"}}},
	}}}, nil
}
func (*pullsForge) State(context.Context, string) (string, error) { return "", spec.ErrNotBuilt }
func (*pullsForge) DefaultBranch(context.Context, string) (string, error) {
	return "", spec.ErrNotBuilt
}
func (*pullsForge) Protection(context.Context, string, string) (spec.Protection, error) {
	return spec.Protection{}, spec.ErrNotBuilt
}
func (*pullsForge) Reviews(context.Context, string) ([]spec.Review, error) {
	return nil, spec.ErrNotBuilt
}
func (*pullsForge) RunLog(context.Context, string, string, string) (spec.RunLogFile, error) {
	return spec.RunLogFile{}, spec.ErrNotBuilt
}
func (*pullsForge) PutRunLog(context.Context, spec.RunLogPut) (string, error) {
	return "", spec.ErrNotBuilt
}
func (*pullsForge) Runs(context.Context, string, time.Time) ([]spec.CIRun, error) {
	return nil, spec.ErrNotBuilt
}
func (*pullsForge) Run(context.Context, string, string) (spec.CIRun, error) {
	return spec.CIRun{}, spec.ErrNotBuilt
}
func (*pullsForge) Checks(context.Context, string, string) ([]spec.Check, error) {
	return nil, spec.ErrNotBuilt
}

// The watch's rounds read the CI runs on the roster's open pull requests at
// most once in ciEvery, whatever runs them, and say once, when it starts and
// when it ends, that the forge could not be read; with no forge wired a round
// reads nothing and says nothing (#4209).
//
// What it costs when this fails: a watch whose rounds run every few seconds
// spends the machine's shared forge budget on one fleet, or prints the same
// unread line every round.
func TestTheWatchReadsCIRunsOnceInItsIntervalAndSaysAnUnreadOnce(t *testing.T) { //nolint:paralleltest // serial: capture takes the process's streams, and ciForge is the package's
	now := time.Now()
	fl := &crew{Dirs: paths.Dirs{State: t.TempDir(), Data: t.TempDir()}, Now: func() time.Time { return now },
		Roster: &formation.Formation{Project: "acme", Agents: []formation.Agent{{Name: "builder-2", ReportsTo: "lead-b", Repo: "acme/shop"}}}}
	forge := &pullsForge{}
	swap(t, &ciForge, func() spec.Forge { return forge })
	swap(t, &EngineKept, func(string) spec.EngineKept { return &contract.Kept{} })
	ctx, c := context.Background(), newCIWatch()
	if found := c.round(ctx, fl); len(found) != 1 || found[0].Agent != "builder-2" || forge.reads != 1 {
		t.Fatalf("the first round found %+v in %d reads", found, forge.reads)
	}
	now = now.Add(ciEvery - time.Second)
	if found := c.round(ctx, fl); len(found) != 0 || forge.reads != 1 {
		t.Errorf("a round inside ciEvery read the forge again: %+v, %d reads", found, forge.reads)
	}

	forge.err = errors.New("HTTP 502")
	out, _ := capture(t, func() int {
		now = now.Add(ciEvery)
		c.round(ctx, fl)
		now = now.Add(ciEvery)
		c.round(ctx, fl)
		return 0
	})
	if strings.Count(out, "could not be read") != 1 || !strings.Contains(out, "acme/shop: HTTP 502") || forge.reads != 3 {
		t.Errorf("two unread reads (%d reads in all) said:\n%s", forge.reads, out)
	}
	forge.err = nil
	out, _ = capture(t, func() int { now = now.Add(ciEvery); c.round(ctx, fl); return 0 })
	says(t, "a read after an unread one", out, "read again")

	swap(t, &ciForge, func() spec.Forge { return nil })
	out, n := capture(t, func() int { return len(newCIWatch().round(ctx, fl)) })
	if out != "" || n != 0 {
		t.Errorf("no forge wired found %d and said: %s", n, out)
	}
}
