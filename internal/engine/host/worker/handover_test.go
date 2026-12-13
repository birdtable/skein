package worker

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/birdtable/go-testkit"
	"github.com/birdtable/go-testkit/fake"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// I2: no two workers apply for one fleet at once. A fleet goes through on
// call, owned (listed anew, with the environment of the command that kept
// it), let go, on call again and owned again; at no point does a worker
// start while another of its name has not ended. The order is read from
// what the pool says, a worker's start and its end in turn, since the
// fleet's turn is a channel inside one process and holds two workers of one
// name apart nowhere else.
//
// It fails when a "worker starts" line comes with the worker before it not
// ended: "tidy's worker starts while its worker before it has not ended".
// It holds at the head it branches from: it guards the pool's one worker per
// name while the hand-over is changed.
//
// What it costs when this fails: a round plans beside a Command applying
// for the same fleet, and both write one fleet's database and its agents.
func TestI2NoTwoWorkersOfOneFleetRunAtOnce(t *testing.T) {
	t.Parallel()
	dir := isolate.TempDir(t)
	runs := filepath.Join(dir, "runs")
	program := fake.Program(t, dir, "worker", fake.AppendArgs(runs), fake.Sleep(600*time.Millisecond))
	tidy := fleetIn(t, dir, "tidy")
	onCall := tidy
	onCall.OnCall = true
	owned := tidy
	owned.Env = map[string]string{"SKEIN_ENGINE_ROUNDS": "named"}
	var mu sync.Mutex
	var fleets []spec.Fleet
	read := make(chan struct{}, 1)
	set := func(f ...spec.Fleet) {
		mu.Lock()
		defer mu.Unlock()
		fleets = f
	}
	set(onCall)
	s := newSaid()
	stop := inBackground(t, spec.Workers{
		Program: program,
		Args:    func(f spec.Fleet) []string { return []string{f.Name} },
		Env:     func(spec.Fleet) []string { return testkit.Clean(os.Environ()) },
		Fleets: func() ([]spec.Fleet, error) {
			mu.Lock()
			defer mu.Unlock()
			select {
			case read <- struct{}{}:
			default:
			}
			return slices.Clone(fleets), nil
		},
		Every: 20 * time.Millisecond, Again: 20 * time.Millisecond, Grace: 10 * time.Second, Say: s.say,
	})
	until(t, s, read, "the worker on call", func() bool { return ran(runs, "tidy") == 1 })
	set(owned) // handed over: the owned worker starts only after the worker on call ends
	until(t, s, read, "the owned worker", func() bool { return ran(runs, "tidy") >= 2 })
	set() // let go at once, while the owned worker runs
	until(t, s, read, "the owned worker's end", func() bool { return s.has("its worker ends") })
	n := ran(runs, "tidy")
	set(onCall)
	until(t, s, read, "the second worker on call", func() bool { return ran(runs, "tidy") > n })
	n = ran(runs, "tidy")
	set(owned)
	until(t, s, read, "the owned worker again", func() bool { return ran(runs, "tidy") > n })
	stop()

	live := false
	for l := range strings.SplitSeq(s.String(), "\n") {
		switch {
		case strings.Contains(l, "tidy's worker starts"):
			if live {
				t.Errorf("tidy's worker starts while its worker before it has not ended; said:\n%s", s)
				return
			}
			live = true
		case strings.Contains(l, "tidy's worker on call ended"), strings.Contains(l, "tidy's worker is ended"), strings.Contains(l, "tidy's worker ended:"):
			live = false
		}
	}
}
