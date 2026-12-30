package jobtake

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/spec/contract"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// A take keeps its run in the job history as it starts, with no end, and
// the release keeps its end, exit and the strain there over the same row;
// an Engine that is down is said once in the run, and the slot is freed all
// the same.
//
// What it costs when this fails: skein job history has no run to read a
// landing's wait and run time from, or a down Engine holds or fails a job.
func TestATakeKeepsItsRunAtTheTakeAndTheRelease(t *testing.T) {
	t.Parallel()
	kept := &contract.Kept{}
	loads := []float64{2.5, 9}
	pulse := func() (*float64, string) {
		l := loads[0]
		loads = loads[1:]
		return &l, "normal"
	}
	var said []string
	tell := func(f string, a ...any) { said = append(said, fmt.Sprintf(f, a...)) }
	h := History{Runs: kept, Machine: "box", Kind: "builder", Priority: 0, Pulse: pulse}
	tk := Ask(paths.Dirs{}, "acme", "builder-2", "check", "task check").Keeping(h)
	tk.Taken(t.Context(), 1, tell)
	runs, err := kept.JobRuns(t.Context(), spec.JobRunsAsk{Machine: "box"})
	if err != nil || len(runs) != 1 || runs[0].EndedAt != nil || runs[0].Slot != 1 || *runs[0].LoadStart != 2.5 ||
		runs[0].Agent != "builder-2" || runs[0].Kind != "builder" || runs[0].Command != "task check" || runs[0].QueuedAt.After(runs[0].StartedAt) {
		t.Fatalf("after the take: %+v (%v)", runs, err)
	}
	freed := false
	tk.Release(t.Context(), func() error { freed = true; return nil }, 3, tell)
	runs, err = kept.JobRuns(t.Context(), spec.JobRunsAsk{Machine: "box"})
	if err != nil || len(runs) != 1 || runs[0].EndedAt == nil || *runs[0].Exit != 3 || *runs[0].LoadEnd != 9 || runs[0].PressureEnd != "normal" || !freed {
		t.Fatalf("after the release: %+v (%v), freed %v", runs, err, freed)
	}
	if strings.Contains(strings.Join(said, ""), "job history") {
		t.Errorf("a kept run said %q", said)
	}

	down := &contract.Kept{Down: errors.New("skein is not up")}
	said, freed = nil, false
	tk = Ask(paths.Dirs{}, "acme", "builder-2", "check", "task check").Keeping(History{Runs: down, Machine: "box"})
	tk.Taken(t.Context(), 0, tell)
	tk.Release(t.Context(), func() error { freed = true; return nil }, 0, tell)
	if n := strings.Count(strings.Join(said, ""), "was not kept in the job history now, and is sent again at the next: skein is not up"); n != 1 || !freed {
		t.Errorf("a down Engine was said %d times (want 1), freed %v: %q", n, freed, said)
	}
}

// The take's line in the ledger says the whole seconds between the ask and the
// slot, 0 where the slot was free: both times are set here, so no machine's
// speed is in the count.
//
// What it costs when this fails: a queue reads as free while runs wait in it,
// or as full while none does.
func TestATakesLineSaysHowLongItWaited(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		wait time.Duration
		want int64
	}{{0, 0}, {900 * time.Millisecond, 0}, {90*time.Second + 900*time.Millisecond, 90}} {
		d := paths.Dirs{State: isolate.TempDir(t)}
		tk := Ask(d, "acme", "builder-2", "check", "task check")
		tk.asked, tk.taken = at, at.Add(c.wait)
		tk.Release(t.Context(), func() error { return nil }, 0, func(f string, a ...any) { t.Errorf(f, a...) })
		lines, _, err := ledger.Read(d, "acme")
		if err != nil || len(lines) != 1 || lines[0].Take == nil {
			t.Fatalf("a wait of %s: ledger lines %+v (%v), want one take", c.wait, lines, err)
		}
		if got := lines[0].Take.WaitedS; got != c.want {
			t.Errorf("a wait of %s is written as %d s, want %d", c.wait, got, c.want)
		}
	}
}

// A run whose mean load went above the machine's cores and that ended timed
// out or killed is kept as load-suspect and says so to its caller; any other
// red one, as a compile error, is not: its load is no evidence of its cause.
func TestARedRunUnderALoadAboveTheCoresIsLoadSuspect(t *testing.T) {
	t.Parallel()
	one := func(v float64) *float64 { return &v }
	for _, c := range []struct {
		name    string
		exit    int
		mean    *float64
		suspect bool
	}{
		{"timed out above the cores", 124, one(62), true},
		{"killed above the cores", 137, one(62), true},
		{"a compile error above the cores", 2, one(17), false},
		{"timed out within the cores", 124, one(8), false},
		{"red within the cores", 1, one(8), false},
		{"green above the cores", 0, one(62), false},
		{"red with the load unread", 1, nil, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			kept := &contract.Kept{}
			var said []string
			tell := func(f string, a ...any) { said = append(said, fmt.Sprintf(f, a...)) }
			cpu, rss := 12.5, int64(3<<30)
			h := History{Runs: kept, Machine: "box", Measure: func() func() Measured {
				return func() Measured {
					return Measured{CPUS: &cpu, RSSPeak: &rss, LoadMax: c.mean, LoadMean: c.mean, Cores: 15}
				}
			}}
			tk := Ask(paths.Dirs{}, "acme", "builder-2", "check", "task check").Keeping(h)
			tk.Taken(t.Context(), 1, tell)
			tk.Release(t.Context(), func() error { return nil }, c.exit, tell)
			runs, err := kept.JobRuns(t.Context(), spec.JobRunsAsk{Machine: "box"})
			if err != nil || len(runs) != 1 {
				t.Fatalf("runs %+v (%v)", runs, err)
			}
			r := runs[0]
			if r.LoadSuspect != c.suspect || *r.CPUS != cpu || *r.RSSPeak != rss {
				t.Errorf("kept %+v, suspect want %v", r, c.suspect)
			}
			if got := strings.Contains(strings.Join(said, ""), "rerun alone before you diagnose"); got != c.suspect {
				t.Errorf("said %q, want the line %v", said, c.suspect)
			}
		})
	}
}

// A run the Engine did not answer for is kept in a file and sent by the
// next take, so a busy Engine loses none from the job history.
//
// What it costs when this fails: runs taken while the Engine is slow are
// missing from skein job history for good.
func TestARunTheEngineMissedIsSentAtTheNextTake(t *testing.T) {
	t.Parallel()
	d := paths.Dirs{State: isolate.TempDir(t)}
	var said []string
	tell := func(f string, a ...any) { said = append(said, fmt.Sprintf(f, a...)) }
	down := &contract.Kept{Down: errors.New("no answer within 2s")}
	tk := Ask(d, "acme", "builder-2", "tests", "go test").Keeping(History{Runs: down, Machine: "box"})
	tk.Taken(t.Context(), 1, tell)
	tk.Release(t.Context(), func() error { return nil }, 0, tell)

	up := &contract.Kept{}
	next := Ask(d, "acme", "builder-2", "tests", "go test").Keeping(History{Runs: up, Machine: "box"})
	next.Taken(t.Context(), 2, tell)
	runs, err := up.JobRuns(t.Context(), spec.JobRunsAsk{Machine: "box"})
	if err != nil || len(runs) != 2 {
		t.Fatalf("after the next take the history holds %d runs (%v); want the missed run and the new one: %+v", len(runs), err, runs)
	}
	var ended int
	for _, r := range runs {
		if r.EndedAt != nil {
			ended++
		}
	}
	if ended != 1 {
		t.Errorf("%d runs ended in the history, want the missed run's end kept: %+v", ended, runs)
	}
}

// A run of a proving command keeps its tier and its tree at the take, and at
// the release keeps the tree only where it is read again unchanged: a tree
// the command changed, or left unclean, proves nothing.
//
// What it costs when this fails: a run that wrote into its worktree (a
// golden, a generated file) is recorded as a proof of the tree it started on,
// and the push of that tree skips its check.
func TestAProvingRunKeepsItsTreeOnlyWhereItIsUnchanged(t *testing.T) {
	t.Parallel()
	const tree = "d94de7d3c1a05b6e8f2a41b7c9d0e3f5a6b7c8d9"
	tell := func(string, ...any) {}
	for _, c := range []struct {
		name, now, want string
	}{
		{"unchanged", tree, tree},
		{"changed", "e94de7d3c1a05b6e8f2a41b7c9d0e3f5a6b7c8d9", ""},
		{"left unclean", "", ""},
	} {
		kept := &contract.Kept{}
		tk := Ask(paths.Dirs{}, "acme", "builder-2", "tiers", "npm run gates -- --tier=stop").Keeping(History{Runs: kept, Machine: "box"})
		tk.proving("stop", tree, func() string { return c.now })
		tk.Taken(t.Context(), 0, tell)
		runs, err := kept.JobRuns(t.Context(), spec.JobRunsAsk{Machine: "box"})
		if err != nil || len(runs) != 1 || runs[0].Tree != tree || runs[0].Proves != "stop" {
			t.Fatalf("%s, after the take: %+v (%v)", c.name, runs, err)
		}
		tk.Release(t.Context(), func() error { return nil }, 0, tell)
		runs, err = kept.JobRuns(t.Context(), spec.JobRunsAsk{Machine: "box"})
		if err != nil || len(runs) != 1 || runs[0].Tree != c.want || runs[0].Proves != "stop" {
			t.Errorf("%s, after the release: tree %q tier %q (%v), want tree %q", c.name, runs[0].Tree, runs[0].Proves, err, c.want)
		}
	}
}
