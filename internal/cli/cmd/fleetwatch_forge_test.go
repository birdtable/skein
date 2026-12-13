package cmd

import (
	"context"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/facts/ledger"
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
// of the roster's repos, no CI run and no agent's ticket, which every fleet on the machine would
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
	p := newProject(t, onDemandSolo)
	roster, err := os.ReadFile(p.file)
	if err != nil {
		t.Fatal(err)
	}
	dryRun(t, false)
	// solo is down, on demand, with a ticket on its ledger line: the restart
	// rule's live work is its folder, never the ticket's state on the forge
	for _, l := range []ledger.Line{
		{At: time.Now().Add(-2 * time.Hour), Project: "acme", Agent: "solo", Action: ledger.Started, Reason: "declared, not running"},
		{At: time.Now().Add(-time.Hour), Project: "acme", Agent: "solo", Action: ledger.Sent, Reason: "a note", By: "hub", Ticket: "me/acme#7"},
	} {
		if err := ledger.Append(envDirs(t), l); err != nil {
			t.Fatal(err)
		}
	}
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
		t.Errorf("a round of a roster of me/acme, solo down on demand with a ticket, made %d forge calls: %v", n, forge.calls)
	}
}

// onDemandSolo is a roster of a lead and an on-demand builder, on me/acme.
const onDemandSolo = `project = "acme"
skein = "0.1"
launcher = "tmux"
cap = 10

[agents]
hub  = { kind = "lead", repo = "me/acme" }
solo = { kind = "builder", start = "on-demand", reports_to = "hub", repo = "me/acme" }
`
