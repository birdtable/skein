package cmd

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/formation"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/spec/contract"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// countingForge is a forge that counts every call made of it, by method,
// and answers Runs with no run, or err; it answers nothing else.
type countingForge struct {
	mu    sync.Mutex
	calls map[string]int
	err   error
}

func (f *countingForge) call(name string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.calls == nil {
		f.calls = map[string]int{}
	}
	f.calls[name]++
}

func (f *countingForge) count(name string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for k, v := range f.calls {
		if name == "" || k == name {
			n += v
		}
	}
	return n
}

func (f *countingForge) Pulls(context.Context, string) ([]spec.Pull, error) {
	f.call("Pulls")
	return nil, spec.ErrNotBuilt
}
func (f *countingForge) State(context.Context, string) (string, error) {
	f.call("State")
	return "", spec.ErrNotBuilt
}
func (f *countingForge) DefaultBranch(context.Context, string) (string, error) {
	f.call("DefaultBranch")
	return "", spec.ErrNotBuilt
}
func (f *countingForge) Protection(context.Context, string, string) (spec.Protection, error) {
	f.call("Protection")
	return spec.Protection{}, spec.ErrNotBuilt
}
func (f *countingForge) Reviews(context.Context, string) ([]spec.Review, error) {
	f.call("Reviews")
	return nil, spec.ErrNotBuilt
}
func (f *countingForge) RunLog(context.Context, string, string, string) (spec.RunLogFile, error) {
	f.call("RunLog")
	return spec.RunLogFile{}, spec.ErrNotBuilt
}
func (f *countingForge) PutRunLog(context.Context, spec.RunLogPut) (string, error) {
	f.call("PutRunLog")
	return "", spec.ErrNotBuilt
}
func (f *countingForge) Runs(context.Context, string, time.Time) ([]spec.CIRun, error) {
	f.call("Runs")
	return nil, f.err
}
func (f *countingForge) Run(context.Context, string, string) (spec.CIRun, error) {
	f.call("Run")
	return spec.CIRun{}, spec.ErrNotBuilt
}
func (f *countingForge) Checks(context.Context, string, string) ([]spec.Check, error) {
	f.call("Checks")
	return nil, spec.ErrNotBuilt
}

// A worker's round makes no call of the forge for CI: it sweeps no repo's
// open pull requests, whatever repos the roster names. It reads only the runs
// of a repo an agent waits on (skein wait), at most once in waitEvery, and
// says once that it could not; with no forge wired it reads nothing and says
// nothing.
//
// What it costs when this fails: every fleet's worker queries every repo of
// its roster every few minutes, out of the GitHub budget the machine's agents
// share, and their own gh calls are refused.
func TestARoundMakesNoForgeCallForCI(t *testing.T) { //nolint:paralleltest // serial: capture takes the process's streams, and waitForge is the package's
	now := time.Now()
	fl := &crew{Dirs: paths.Dirs{State: isolate.TempDir(t), Data: isolate.TempDir(t)}, Now: func() time.Time { return now },
		Roster: &formation.Formation{Project: "acme", Agents: []formation.Agent{{Name: "builder-2", ReportsTo: "lead-b", Repo: "acme/shop"}},
			Repos: map[string]formation.RepoSettings{"acme/site": {}}}}
	forge := &countingForge{}
	kept := &contract.Kept{}
	swap(t, &waitForge, func() spec.Forge { return forge })
	swap(t, &EngineKept, func(string) spec.EngineKept { return kept })
	ctx, c := context.Background(), newWaitWatch()
	if found := c.round(ctx, fl); len(found) != 0 || forge.count("") != 0 {
		t.Fatalf("a round with no wait found %+v in %v forge calls", found, forge.calls)
	}

	if err := kept.PutWait(ctx, "acme", spec.Wait{Agent: "builder-2", Repo: "acme/shop", Ref: "v1.0.0", Since: now, Until: now.Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	now = now.Add(waitEvery)
	c.round(ctx, fl)
	if forge.count("Runs") != 1 || forge.count("") != 1 {
		t.Fatalf("a round with one wait made %v forge calls, want one Runs", forge.calls)
	}
	now = now.Add(waitEvery - time.Second)
	if c.round(ctx, fl); forge.count("") != 1 {
		t.Errorf("a round inside waitEvery read the forge again: %v", forge.calls)
	}

	forge.err = errors.New("HTTP 502")
	out, _ := capture(t, func() int {
		now = now.Add(waitEvery)
		c.round(ctx, fl)
		now = now.Add(waitEvery)
		c.round(ctx, fl)
		return 0
	})
	if strings.Count(out, "could not be read") != 1 || !strings.Contains(out, "acme/shop: HTTP 502") || forge.count("Pulls") != 0 {
		t.Errorf("two unread reads (%v calls in all) said:\n%s", forge.calls, out)
	}
	forge.err = nil
	out, _ = capture(t, func() int { now = now.Add(waitEvery); c.round(ctx, fl); return 0 })
	says(t, "a read after an unread one", out, "read again")

	swap(t, &waitForge, func() spec.Forge { return nil })
	out, n := capture(t, func() int { return len(newWaitWatch().round(ctx, fl)) })
	if out != "" || n != 0 {
		t.Errorf("no forge wired found %d and said: %s", n, out)
	}
}
