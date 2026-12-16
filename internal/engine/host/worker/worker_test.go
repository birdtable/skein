package worker

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/birdtable/go-testkit"
	"github.com/birdtable/go-testkit/fake"

	"github.com/birdtable/skein/internal/adapters/proc"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
	"github.com/birdtable/skein/internal/tooling/standin"
)

// said is what a Run told its Say, and a signal on each line.
type said struct {
	mu      sync.Mutex
	lines   []string
	changed chan struct{}
}

func newSaid() *said { return &said{changed: make(chan struct{})} }

func (s *said) say(format string, a ...any) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.lines = append(s.lines, strings.TrimSpace(fmt.Sprintf(format, a...)))
	close(s.changed)
	s.changed = make(chan struct{})
}

// count is how many lines said hold part.
func (s *said) count(part string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for _, l := range s.lines {
		if strings.Contains(l, part) {
			n++
		}
	}
	return n
}

func (s *said) has(part string) bool { return s.count(part) > 0 }

// next is closed at the next line said.
func (s *said) next() <-chan struct{} {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.changed
}

func (s *said) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return strings.Join(s.lines, "\n")
}

// until waits for ok, read again at each line said and each signal on
// tick, failing t with what was said after a minute. The signal of the next
// line is taken before ok is read, so a line said while ok reads wakes it:
// taken after, it is the signal of the line after that one.
func until(t *testing.T, s *said, tick <-chan struct{}, what string, ok func() bool) {
	t.Helper()
	deadline := time.After(time.Minute)
	for {
		next := s.next()
		if ok() {
			return
		}
		select {
		case <-next:
		case <-tick:
		case <-deadline:
			t.Fatalf("%s did not come within a minute; said:\n%s", what, s)
		}
	}
}

// A line said after until reads what it waits for, and before it waits,
// wakes it to read again.
//
// What it costs when this fails: a test of the worker waits its whole
// minute and fails for a line it was not woken by (a worker kept, its start
// said, and nothing said after while it runs), though the worker did right.
func TestUntilWakesForALineSaidWhileItReads(t *testing.T) {
	t.Parallel()
	s := newSaid()
	reads := 0
	until(t, s, nil, "the read after a line said while it read", func() bool {
		reads++
		if reads == 1 {
			s.say("said after the read, before the wait")
			return false
		}
		return true
	})
}

// standIn is a fake program for every fleet's worker, run with the fleet's
// name, which notes each run in runs: fleet a exits 2 on its first run and
// dies as a Go panic does, its trace on stderr and code 2, on its second;
// every other run waits until it is ended.
func standIn(t *testing.T, dir string) (program, runs string) {
	t.Helper()
	runs = filepath.Join(dir, "runs")
	once, twice := filepath.Join(dir, "a.once"), filepath.Join(dir, "a.twice")
	panics := []fake.Step{fake.AppendFile(twice, "x"), fake.Err("panic: fleet a's worker panics\n\ngoroutine 1 [running]:\n"), fake.Exit(2)}
	program = fake.Program(t, dir, "worker", fake.AppendArgs(runs),
		fake.When("a", fake.IfExists(once,
			[]fake.Step{fake.IfExists(twice, []fake.Step{fake.Sleep(time.Hour)}, panics)},
			[]fake.Step{fake.AppendFile(once, "x"), fake.Exit(2)})),
		fake.Sleep(time.Hour))
	return program, runs
}

// ran is how many runs of fleet name runs notes.
func ran(runs, name string) int {
	b, _ := os.ReadFile(runs)
	n := 0
	for f := range strings.FieldsSeq(string(b)) {
		if f == name {
			n++
		}
	}
	return n
}

// standIns is the Workers whose worker is the stand-in, for the fleets
// list gives, and the file the stand-in notes its runs in.
func standIns(t *testing.T, dir string, list func() ([]spec.Fleet, error), s *said) (spec.Workers, string) {
	t.Helper()
	program, runs := standIn(t, dir)
	return spec.Workers{
		Program: program,
		Args:    func(f spec.Fleet) []string { return []string{f.Name} },
		Env:     func(spec.Fleet) []string { return testkit.Clean(os.Environ()) },
		Fleets:  list,
		Every:   20 * time.Millisecond, Again: 20 * time.Millisecond, Grace: 10 * time.Second, Say: s.say,
	}, runs
}

// fleetIn is a fleet named name whose roster is in a folder of its own in dir.
func fleetIn(t *testing.T, dir, name string) spec.Fleet {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(dir, name), 0o700); err != nil {
		t.Fatal(err)
	}
	return spec.Fleet{Name: name, File: filepath.Join(dir, name, "skein.toml")}
}

// inBackground is Run in the background, ended by the cleanup or by its stop.
func inBackground(t *testing.T, c spec.Workers) (stop func()) {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- Run(ctx, c) }()
	var once sync.Once
	stop = func() {
		once.Do(func() {
			cancel()
			select {
			case err := <-done:
				if err != nil {
					t.Errorf("Run: %v", err)
				}
			case <-time.After(time.Minute):
				t.Error("Run did not return within a minute of its end")
			}
		})
	}
	t.Cleanup(stop)
	return stop
}

// One fleet's worker exits 2, then dies of a panic, and a third fleet's
// start panics in the Engine itself: each is run again, and the other
// fleet's worker runs on, started once and never ended.
//
// What it costs when this fails: one fleet's fault takes every fleet's
// watch down with it, so no agent on the machine is woken or restarted.
func TestAFaultInOneFleetsWorkerEndsNoOther(t *testing.T) {
	t.Parallel()
	dir := isolate.TempDir(t)
	fleets := []spec.Fleet{fleetIn(t, dir, "a"), fleetIn(t, dir, "b"), fleetIn(t, dir, "c")}
	s := newSaid()
	c, runs := standIns(t, dir, func() ([]spec.Fleet, error) { return fleets, nil }, s)
	var panicked sync.Once
	c.Log = func(f spec.Fleet) (string, error) {
		if f.Name == "c" {
			panicked.Do(func() { panic("fleet c's start panics") })
		}
		return filepath.Join(dir, "logs", f.Name+".log"), nil
	}
	stop := inBackground(t, c)

	until(t, s, nil, "fleet a's exit, its panic and its third start, and c's start again", func() bool {
		return s.count("a's worker ended: exit 2") >= 2 && s.count("a's worker starts") >= 3 && s.count("c's worker starts") >= 2
	})
	if !s.has("c's worker ended: its start panicked") {
		t.Errorf("fleet c's panic in the Engine is not said:\n%s", s)
	}
	if n := ran(runs, "a"); n < 2 {
		t.Errorf("fleet a's worker ran %d times", n)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "logs", "a.log")); !strings.Contains(string(b), "panic: fleet a's worker panics") {
		t.Errorf("fleet a's panic is not in its log:\n%s", b)
	}
	if s.count("b's worker starts") != 1 || s.has("b's worker ended") || ran(runs, "b") != 1 {
		t.Fatalf("fleet b's worker was ended or run again (%d runs):\n%s", ran(runs, "b"), s)
	}
	stop()
	if !s.has("b's worker is ended") {
		t.Errorf("Run's end did not end fleet b's worker:\n%s", s)
	}
}

// A stop that comes while match waits on one fleet's worker ends the
// other fleets' workers too, and match then finds them ended: it starts
// none of them again on the stopped Run, whose list is from before the
// stop. The engine's nightly race run saw acme's worker start after the
// stop, and be ended twice.
//
// What it costs when this fails: an engine's stop starts a fleet's worker
// once more as it ends, and says that fleet's worker ended twice.
func TestAStopStartsNoWorkerAgain(t *testing.T) {
	t.Parallel()
	s := newSaid()
	c := pool{spec.Workers{Program: "/nonexistent/worker", Args: func(spec.Fleet) []string { return nil },
		Env: func(spec.Fleet) []string { return nil }, Every: time.Minute, Again: time.Minute, Say: s.say}}
	ctx, stop := context.WithCancel(t.Context())
	stop()
	acme := spec.Fleet{Name: "acme", File: "/srv/acme/skein.toml"}
	ended := make(chan struct{})
	close(ended)
	workers := map[string]*running{"acme": {fleet: acme, end: func() {}, done: ended}}
	c.match(ctx, workers, []spec.Fleet{acme})
	if w, ok := workers["acme"]; ok {
		<-w.done
		t.Errorf("a stopped Run started acme's worker again:\n%s", s)
	}
}

// A fleet taken off the list has its worker ended and not run again, and
// one added has one started.
//
// What it costs when this fails: down leaves a fleet's watch running, or
// up --apply --watch's fleet gets none until the Engine starts again.
func TestTheListDecidesWhichFleetsHaveAWorker(t *testing.T) {
	t.Parallel()
	dir := isolate.TempDir(t)
	var mu sync.Mutex
	fleets := []spec.Fleet{fleetIn(t, dir, "b")}
	read := make(chan struct{}, 1)
	readings := 0
	list := func() ([]spec.Fleet, error) {
		mu.Lock()
		defer mu.Unlock()
		readings++
		select {
		case read <- struct{}{}:
		default:
		}
		return slices.Clone(fleets), nil
	}
	s := newSaid()
	c, runs := standIns(t, dir, list, s)
	inBackground(t, c)
	until(t, s, read, "fleet b's worker", func() bool { return ran(runs, "b") == 1 })

	d := fleetIn(t, dir, "d")
	mu.Lock()
	fleets, readings = []spec.Fleet{d}, 0
	mu.Unlock()
	until(t, s, read, "fleet d's worker, b's end and five of the list's readings", func() bool {
		mu.Lock()
		n := readings
		mu.Unlock()
		return ran(runs, "d") == 1 && s.has("b's worker is ended") && n >= 5
	})
	if got := ran(runs, "b"); got != 1 {
		t.Errorf("fleet b's worker ran again off the list: %d runs\n%s", got, s)
	}
}

// A worker on call is not ended for leaving the list, so a Command it
// applies is never cut off: it ends of itself, and is not run again while
// its fleet is off the list. Listed on call again, for a new Command, the
// fleet has a worker again.
//
// What it costs when this fails: the Engine kills a start half made, or a
// fleet never handed over keeps a worker, or never gets a second one.
func TestAWorkerOnCallEndsOfItselfAndOnlyThen(t *testing.T) {
	t.Parallel()
	dir := isolate.TempDir(t)
	runs := filepath.Join(dir, "runs")
	program := fake.Program(t, dir, "worker", fake.AppendArgs(runs), fake.Sleep(3*time.Second))
	tidy := fleetIn(t, dir, "tidy")
	tidy.OnCall = true
	var mu sync.Mutex
	fleets := []spec.Fleet{tidy}
	read := make(chan struct{}, 1)
	readings := 0
	list := func() ([]spec.Fleet, error) {
		mu.Lock()
		defer mu.Unlock()
		readings++
		select {
		case read <- struct{}{}:
		default:
		}
		return slices.Clone(fleets), nil
	}
	s := newSaid()
	inBackground(t, spec.Workers{
		Program: program,
		Args:    func(f spec.Fleet) []string { return []string{f.Name} },
		Env:     func(spec.Fleet) []string { return testkit.Clean(os.Environ()) },
		Fleets:  list,
		Every:   20 * time.Millisecond, Again: 20 * time.Millisecond, Grace: 10 * time.Second, Say: s.say,
	})
	until(t, s, read, "tidy's worker on call", func() bool { return ran(runs, "tidy") == 1 })

	mu.Lock()
	fleets = nil // its time on call is up while it still applies
	mu.Unlock()
	until(t, s, read, "tidy's worker's own end", func() bool { return s.has("tidy's worker on call ended") })
	if s.has("its worker ends") || s.has("tidy's worker is ended") {
		t.Errorf("tidy's worker on call was ended for leaving the list:\n%s", s)
	}
	mu.Lock()
	readings = 0
	mu.Unlock()
	until(t, s, read, "five of the list's readings", func() bool { mu.Lock(); defer mu.Unlock(); return readings >= 5 })
	if got := ran(runs, "tidy"); got != 1 {
		t.Errorf("tidy's worker on call ran again off the list: %d runs\n%s", got, s)
	}

	mu.Lock()
	fleets = []spec.Fleet{tidy} // a new Command
	mu.Unlock()
	until(t, s, read, "tidy's second worker on call", func() bool { return ran(runs, "tidy") == 2 })
}

// A worker on call that ends of itself, its wait for a Command over with
// none, ended cleanly, whatever the list says: where its fleet is still
// listed (its time on call is the Command's bound, longer than the worker's
// wait), that is not a crash, so it is not held back by a pause, not counted
// toward Most and not followed by "off the list".
//
// What it costs when this fails: the log of a fleet's idle worker on call
// reads as a flap (starts, exit 0, runs again in 10s, off the list, starts),
// and a few Commands in an hour hold the worker, so the fleet's next Command
// finds none to answer it.
func TestAWorkerOnCallThatEndsIdleWhileListedIsNoCrash(t *testing.T) {
	t.Parallel()
	dir := isolate.TempDir(t)
	runs := filepath.Join(dir, "runs")
	tidy := fleetIn(t, dir, "tidy")
	tidy.OnCall = true
	s := newSaid()
	stop := inBackground(t, spec.Workers{
		Program: fake.Program(t, dir, "idle", fake.AppendArgs(runs), fake.Sleep(100*time.Millisecond)),
		Args:    func(f spec.Fleet) []string { return []string{f.Name} },
		Env:     func(spec.Fleet) []string { return testkit.Clean(os.Environ()) },
		Fleets:  func() ([]spec.Fleet, error) { return []spec.Fleet{tidy}, nil }, // listed throughout
		Every:   20 * time.Millisecond, Again: 20 * time.Millisecond, Grace: 10 * time.Second, Say: s.say,
		Most: 2, Window: time.Hour,
	})
	until(t, s, nil, "four ends of tidy's worker on call", func() bool { return s.count("tidy's worker on call ended: exit 0") >= 4 || s.has("held:") })
	stop()
	for _, bad := range []string{"runs again in", "held:", "off the list"} {
		if s.has(bad) {
			t.Errorf("an idle worker on call, its fleet still listed, said %q:\n%s", bad, s)
		}
	}
	if s.count("tidy's worker on call ended: exit 0") < 4 {
		t.Errorf("tidy's worker on call was not run again after each idle end:\n%s", s)
	}
}

// A fleet's worker that ends at every start runs again after a pause that
// doubles with each end in the window, and once it has ended Most times
// in the window it is held, said once, and not run again before Run ends.
//
// What it costs when this fails: a worker that cannot run is started again
// every ten seconds for as long as the Engine runs, each start a process
// and a database open, and nobody is told it never stays up.
func TestAWorkerThatEndsAtEachStartIsHeldAfterMostWithGrowingPauses(t *testing.T) {
	t.Parallel()
	dir := isolate.TempDir(t)
	runs := filepath.Join(dir, "runs")
	fleets := []spec.Fleet{fleetIn(t, dir, "d")}
	s := newSaid()
	book := &spec.KeepingBook{}
	stop := inBackground(t, spec.Workers{
		Keeping: book,
		Program: fake.Program(t, dir, "dies", fake.AppendArgs(runs), fake.Exit(1)),
		Args:    func(f spec.Fleet) []string { return []string{f.Name} },
		Env:     func(spec.Fleet) []string { return testkit.Clean(os.Environ()) },
		Fleets:  func() ([]spec.Fleet, error) { return fleets, nil },
		Every:   20 * time.Millisecond, Again: 20 * time.Millisecond, Grace: 10 * time.Second, Say: s.say,
		Most: 4, Window: time.Hour,
	})
	until(t, s, nil, "fleet d's worker held", func() bool { return s.has("held since") && s.has("after 4 ends in 1h0m0s") })
	for _, pause := range []string{"runs again in 20ms", "runs again in 40ms", "runs again in 80ms"} {
		if s.count(pause) != 1 {
			t.Errorf("%q said %d times:\n%s", pause, s.count(pause), s)
		}
	}
	got := book.All()
	if len(got) != 1 || got[0].Fleet != "d" || got[0].State != spec.KeepingHeld || got[0].Ends != 4 || got[0].Since.IsZero() {
		t.Fatalf("the call's answer for a held fleet = %+v, want d held after 4 ends", got)
	}
	if line := got[0].Say("exit 1", time.Hour); !s.has(line) {
		t.Errorf("engine.log does not say what the call does, %q:\n%s", line, s)
	}
	stop() // a held worker waits only for its end: nothing more runs before it
	if s.count("held since") != 1 || !s.has("d's worker ended: exit 1; held") || s.has("runs again in 160ms") || s.count("d's worker starts") != 4 || ran(runs, "d") != 4 {
		t.Errorf("held once after 4 runs, and %d runs:\n%s", ran(runs, "d"), s)
	}
}

// A fleet whose worker runs is kept since it started, with the ends it has
// had; a fleet taken off the list is not in the call's answer.
//
// What it costs when this fails: a surface shows a running fleet as held, or
// a held one as running, and queued agents wait with nothing saying why.
func TestAWorkerThatRunsIsKeptSinceItStarted(t *testing.T) {
	t.Parallel()
	dir := isolate.TempDir(t)
	fleets := []spec.Fleet{fleetIn(t, dir, "d")}
	var mu sync.Mutex
	s := newSaid()
	book := &spec.KeepingBook{}
	stop := inBackground(t, spec.Workers{
		Keeping: book,
		Program: fake.Program(t, dir, "stays", fake.AppendArgs(filepath.Join(dir, "runs")), fake.Sleep(time.Minute)),
		Args:    func(f spec.Fleet) []string { return []string{f.Name} },
		Env:     func(spec.Fleet) []string { return testkit.Clean(os.Environ()) },
		Fleets:  func() ([]spec.Fleet, error) { mu.Lock(); defer mu.Unlock(); return fleets, nil },
		Every:   20 * time.Millisecond, Again: 20 * time.Millisecond, Grace: 10 * time.Second, Say: s.say,
		Most: 4, Window: time.Hour,
	})
	until(t, s, nil, "fleet d kept", func() bool { k := book.All(); return len(k) == 1 && k[0].State == spec.KeepingKept })
	mu.Lock()
	fleets = nil
	mu.Unlock()
	until(t, s, nil, "fleet d forgotten", func() bool { return len(book.All()) == 0 })
	stop()
}

// Each end of a fleet's worker is told, with how it ended, before that
// fleet's worker runs again: the Commands the ended one took are answered
// for it before another asks.
//
// What it costs when this fails: a worker that dies with a Command in hand
// leaves its caller waiting its whole bound, five minutes, for an answer no
// worker will send.
func TestEachEndOfAWorkerIsToldBeforeItRunsAgain(t *testing.T) {
	t.Parallel()
	dir := isolate.TempDir(t)
	acme := fleetIn(t, dir, "acme")
	s := newSaid()
	var mu sync.Mutex
	var ends []string
	var endsAtStart []int
	stop := inBackground(t, spec.Workers{
		Program: fake.Program(t, dir, "dies", fake.Exit(3)),
		Args: func(f spec.Fleet) []string {
			mu.Lock()
			defer mu.Unlock()
			endsAtStart = append(endsAtStart, len(ends))
			return []string{f.Name}
		},
		Env:    func(spec.Fleet) []string { return testkit.Clean(os.Environ()) },
		Fleets: func() ([]spec.Fleet, error) { return []spec.Fleet{acme}, nil },
		Every:  20 * time.Millisecond, Again: 20 * time.Millisecond, Grace: 10 * time.Second, Say: s.say,
		Ended: func(f spec.Fleet, why string) {
			mu.Lock()
			defer mu.Unlock()
			ends = append(ends, f.Name+": "+why)
		},
	})
	until(t, s, nil, "acme's worker run three times", func() bool { return s.count("acme's worker starts") >= 3 })
	stop()
	mu.Lock()
	defer mu.Unlock()
	for i, n := range endsAtStart {
		if n != i {
			t.Errorf("start %d of acme's worker came after %d ends were told, want %d: %q", i+1, n, i, ends)
		}
	}
	if len(ends) < 2 || ends[0] != "acme: exit 3" {
		t.Errorf("ends told %q, want each of acme's, exit 3", ends)
	}
}

// A fleet has one worker process at a time: read again and again with the
// same roster and environment it keeps the one it has, and listed anew with
// another environment it has the new one only once the old is gone, so no
// earlier worker of the fleet is ever left running beside the current one.
//
// What it costs when this fails: a second process with a fleet's worker
// command line runs beside the real worker, and two of them take the same
// fleet's Commands and sweeps.
func TestAFleetHasOneWorkerProcessAtATime(t *testing.T) {
	t.Parallel()
	dir := isolate.TempDir(t)
	runs, pidFile := filepath.Join(dir, "runs"), filepath.Join(dir, "pid")
	var mu sync.Mutex
	f := fleetIn(t, dir, "a")
	f.Env = map[string]string{"GEN": "1"}
	readings := 0
	read := make(chan struct{}, 1)
	list := func() ([]spec.Fleet, error) {
		mu.Lock()
		defer mu.Unlock()
		readings++
		select {
		case read <- struct{}{}:
		default:
		}
		return []spec.Fleet{f}, nil
	}
	s := newSaid()
	c := spec.Workers{
		Program: standin.Place(t, dir, "worker"),
		Args:    func(f spec.Fleet) []string { return []string{f.Name} },
		// A worker that takes 300 ms to end once asked: a pool that does not wait for it has two alive.
		Env: func(spec.Fleet) []string {
			return append(testkit.Clean(os.Environ()), "SKEIN_STANDIN_WORKER_RUNS="+runs, "SKEIN_STANDIN_WORKER_PID="+pidFile, "SKEIN_STANDIN_WORKER_LINGER_MS=300")
		},
		Fleets: list,
		Every:  20 * time.Millisecond, Again: 20 * time.Millisecond, Grace: 10 * time.Second, Say: s.say,
	}
	inBackground(t, c)
	pidNow := func() int {
		b, _ := os.ReadFile(pidFile)
		n, _ := strconv.Atoi(strings.TrimSpace(string(b)))
		return n
	}
	until(t, s, read, "the first worker", func() bool { return ran(runs, "a") == 1 && pidNow() > 0 })
	mu.Lock()
	readings = 0
	mu.Unlock()
	until(t, s, read, "ten readings of the same list", func() bool {
		mu.Lock()
		defer mu.Unlock()
		return readings >= 10
	})
	if got := ran(runs, "a"); got != 1 {
		t.Fatalf("the same list read again started a worker: %d runs\n%s", got, s)
	}

	pids := []int{pidNow()}
	for gen := 2; gen <= 4; gen++ {
		mu.Lock()
		f.Env = map[string]string{"GEN": strconv.Itoa(gen)}
		mu.Unlock()
		last := pids[len(pids)-1]
		until(t, s, read, "a worker for the new environment", func() bool { return ran(runs, "a") == gen && pidNow() != last && pidNow() > 0 })
		pids = append(pids, pidNow())
		for i, pid := range pids {
			want := spec.No
			if i == len(pids)-1 {
				want = spec.Yes
			}
			if got := proc.Alive(pid, ""); got != want {
				t.Errorf("after generation %d: worker %d (pid %d) alive = %v, want %v\n%s", gen, i+1, pid, got, want, s)
			}
		}
	}
}
