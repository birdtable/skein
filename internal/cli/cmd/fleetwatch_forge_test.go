package cmd

import (
	"context"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/tickets"
)

// countingForge is a forge that counts every call made of it, by method,
// and answers none.
type countingForge struct {
	mu    sync.Mutex
	calls map[string]int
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
	return nil, spec.ErrNotBuilt
}
func (f *countingForge) Run(context.Context, string, string) (spec.CIRun, error) {
	f.call("Run")
	return spec.CIRun{}, spec.ErrNotBuilt
}
func (f *countingForge) Checks(context.Context, string, string) ([]spec.Check, error) {
	f.call("Checks")
	return nil, spec.ErrNotBuilt
}

// A worker's round makes no call of the forge: it reads no open pull request
// of the roster's repos and no CI run, which every fleet on the machine would
// otherwise spend the shared GitHub budget on, round after round.
//
// What it costs when this fails: every fleet's worker queries every repo of
// its roster every few minutes, out of the GitHub budget the machine's agents
// share, and their own gh calls are refused.
func TestARoundMakesNoForgeCallForCI(t *testing.T) { //nolint:paralleltest // serial: capture takes the process's stdout, and the ticket reader is the process's
	swap(t, &watchGap, 100*time.Millisecond)
	forge := &countingForge{}
	was := tickets.Reader()
	tickets.Set(forge)
	t.Cleanup(func() { tickets.Set(was) })
	p := newProject(t, fmt.Sprintf(twoTops, 10))
	roster, err := os.ReadFile(p.file)
	if err != nil {
		t.Fatal(err)
	}
	dryRun(t, false)
	fl, code := openFleet(envDirs(t), p.file)
	if fl == nil {
		t.Fatal(code)
	}
	rounds := func(n int) bool {
		tick := time.NewTicker(200 * time.Millisecond)
		defer tick.Stop()
		for end := time.After(20 * time.Second); strings.Count(strings.Join(lines(t), "\n"), "watch : ") < n; {
			select {
			case <-end:
				return false
			case <-tick.C:
				_ = os.WriteFile(p.file, roster, 0o600)
				_ = os.Chtimes(p.file, time.Now(), time.Now())
			}
		}
		return true
	}
	capture(t, func() int {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		done := make(chan int)
		go func() { done <- watchFleet(ctx, fl) }()
		if !rounds(1) {
			t.Errorf("no round: %v", lines(t))
		}
		cancel()
		return <-done
	})
	if n := forge.count(""); n != 0 {
		t.Errorf("a round of a roster of me/acme made %d forge calls: %v", n, forge.calls)
	}
}
