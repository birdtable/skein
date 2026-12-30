package jobs

import (
	"context"
	"io"
	"os"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/kernel/paths"
	kspec "github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

const gib = int64(1) << 30

// roomTest is a machine whose free memory the test says, its slots the
// real ones, below a zero reading none at all.
type roomTest struct {
	kspec.JobMachine
	free atomic.Int64
	d    paths.Dirs
	all  map[string]roster.Job
	dir  string
}

func (m *roomTest) Memory() kspec.MemoryReading {
	n := m.free.Load()
	if n < 0 {
		return kspec.MemoryReading{}
	}
	return kspec.MemoryReading{Available: &n}
}

// newRoomTest wires a machine with free bytes free, whose heavy-test has two
// slots and needs 5 GB a run.
func newRoomTest(t *testing.T, free int64) *roomTest {
	t.Helper()
	wired, err := kspec.WiredJobMachine()
	if err != nil {
		t.Fatal(err)
	}
	m := &roomTest{JobMachine: wired, d: paths.Dirs{State: isolate.TempDir(t)}, all: map[string]roster.Job{"heavy-test": {Slots: 2, Memory: "5G"}}}
	m.free.Store(free)
	if m.dir, err = Dir(m.d, "heavy-test"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(kspec.RegisterJobMachine(m))
	return m
}

func (m *roomTest) spec(agent string) Spec {
	s := spec(m.dir, 2, agent, 0)
	s.Holder.Job = "heavy-test"
	return s
}

func (m *roomTest) room(out io.Writer) func(*Holder) string {
	return Room{Dirs: m.d, Jobs: m.all, Name: "heavy-test", Needs: MemoryNeeds(m.all, nil), Out: out}.Short()
}

// A second run waits while the machine has less free than it needs, though a
// slot is free, says so once and pauses hatch's clock, and goes once the
// memory is free, with the first still running.
//
// What it costs when this fails: a second test run starts on a full machine,
// both swap, and each fails on time.
func TestASecondRunWaitsForMemoryAndGoesOnceItIsFree(t *testing.T) { //nolint:paralleltest // serial: it swaps the wired machine
	m := newRoomTest(t, 31*gib/10)
	synctest.Test(t, func(t *testing.T) {
		path, getenv := clockFile(t)
		first, err := AcquireClocked(context.Background(), m.spec("builder"), getenv, roomy, m.room(io.Discard), nil)
		if err != nil {
			t.Fatalf("the only run waited: %v", err)
		}
		defer first.Release()
		// the first has its memory by now
		time.Sleep(memoryClaim) //nolint:forbidigo // the synctest bubble's clock: no real time passes
		var told []string
		var second atomic.Pointer[Held]
		go func() {
			h, err := AcquireClocked(context.Background(), m.spec("builder-2"), getenv, roomy, m.room(io.Discard), func(s string) { told = append(told, s) })
			if err != nil {
				t.Errorf("the second run: %v", err)
			}
			second.Store(h)
		}()
		time.Sleep(10 * time.Minute) //nolint:forbidigo // the synctest bubble's clock: no real time passes
		if second.Load() != nil {
			t.Fatal("the second run went with 3.1 GB free, and it needs 5")
		}
		if n, _, unread := AgentsHolding(m.d, "acme", map[string]int{"heavy-test": 2}); n["builder-2"] != 1 || len(unread) != 0 {
			t.Errorf("the waiting run is not in its agent's hand: %v %q", n, unread)
		}
		m.free.Store(6 * gib)
		time.Sleep(2 * memoryEvery) //nolint:forbidigo // the synctest bubble's clock: no real time passes
		if second.Load() == nil {
			t.Fatal("the second run still waits with 6 GB free")
		}
		_ = second.Load().Release()
		if want := []string{"waits for memory: 3.1 GB free, needs 5.0"}; !slices.Equal(told, want) {
			t.Errorf("told %q, want %q", told, want)
		}
		if said := clockSaid(t, path); said != "wait memory\ngo\n" {
			t.Errorf("the clock: %q", said)
		}
	})
}

// What a run is told by who else runs: one with no other beside it always
// goes; of two that each hold a slot the first to take it goes; one that just
// started is counted at its whole need; and a run inside another's, a job of
// no known size and a memory that can't be read never wait.
//
// What it costs when this fails: two runs each wait for the other for ever, or
// two that start together both take the memory one was promised.
func TestOneRunAlwaysGoes(t *testing.T) { //nolint:paralleltest // serial: it swaps the wired machine
	m := newRoomTest(t, gib)
	if why := m.room(io.Discard)(nil); why != "" {
		t.Errorf("a run alone on the machine: %q", why)
	}
	one, err := Acquire(t.Context(), m.spec("builder"))
	if err != nil {
		t.Fatal(err)
	}
	defer one.Release()
	two, err := Acquire(t.Context(), m.spec("builder-2"))
	if err != nil {
		t.Fatal(err)
	}
	if a, b := m.room(io.Discard)(&one.holder), m.room(io.Discard)(&two.holder); a != "" || b == "" {
		t.Errorf("of two that hold a slot the first was told %q and the second %q", a, b)
	}
	if err := two.Release(); err != nil {
		t.Fatal(err)
	}
	m.free.Store(8 * gib)
	if why := m.room(io.Discard)(nil); why != "waits for memory: 3.0 GB free, needs 5.0 (5.0 more is kept for runs that just started)" {
		t.Errorf("beside a run that just started: %q", why)
	}

	inside := Room{Dirs: m.d, Jobs: m.all, Name: "heavy-test", Needs: MemoryNeeds(m.all, nil), Mark: slotMark("heavy-test", one.Slot, os.Getpid())}
	if inside.Short() != nil {
		t.Error("a run inside another waits for memory, and that one waits for it")
	}
	if (Room{Dirs: m.d, Jobs: m.all, Name: "heavy-test"}).Short() != nil {
		t.Error("a job of no known size waits for memory")
	}
	m.free.Store(-1)
	var out strings.Builder
	short := m.room(&out)
	if a, b := short(nil), short(nil); a != "" || b != "" || strings.Count(out.String(), "the free memory was not checked") != 1 {
		t.Errorf("an unread memory: %q %q, said %q", a, b, out.String())
	}
}

// A job needs the size machine.toml gives it, else the most its last five
// runs used, and one with neither is not known.
//
// What it costs when this fails: a job waits on a size it needed a month ago,
// or is never held back.
func TestAJobNeedsItsSizeOrItsLastRuns(t *testing.T) {
	t.Parallel()
	run := func(job string, gb int64) kspec.JobRun { n := gb * gib; return kspec.JobRun{Job: job, RSSPeak: &n} }
	runs := []kspec.JobRun{run("lint", 9), run("lint", 1), run("lint", 3), run("lint", 2), {Job: "lint"}, run("lint", 1), run("lint", 1), run("heavy-test", 7)}
	got := MemoryNeeds(map[string]roster.Job{"heavy-test": {Memory: "5G"}, "lint": {}, "build": {}}, runs)
	if got["heavy-test"] != 5*gib || got["lint"] != 3*gib || len(got) != 2 {
		t.Errorf("needs %v, want heavy-test 5 GB, lint 3 GB and build unknown", got)
	}
}
