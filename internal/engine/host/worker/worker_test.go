package worker

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/environ"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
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

// runs counts each fleet's runs of a loop.
type runs struct {
	mu sync.Mutex
	by map[string]int
}

// add notes a run of fleet name and is how many it has had.
func (r *runs) add(name string) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.by == nil {
		r.by = map[string]int{}
	}
	r.by[name]++
	return r.by[name]
}

func (r *runs) of(name string) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.by[name]
}

// stays is a loop that notes its run and runs until it is ended.
func (r *runs) stays(ctx context.Context, f spec.Fleet) error {
	r.add(f.Name)
	<-ctx.Done()
	return nil
}

// dies is a loop that notes its run and ends at once with a fault.
func (r *runs) dies(_ context.Context, f spec.Fleet) error {
	r.add(f.Name)
	return errors.New("a fault")
}

// looping is the Workers whose worker is loop, for the fleets list gives,
// each run's environment naming its fleet's GEN.
func looping(loop func(context.Context, spec.Fleet) error, list func() ([]spec.Fleet, error), s *said) spec.Workers {
	return spec.Workers{
		Loop:   loop,
		Env:    func(f spec.Fleet) []string { return []string{"GEN=" + f.Env["GEN"]} },
		Fleets: list,
		Every:  20 * time.Millisecond, Again: 20 * time.Millisecond, Grace: 10 * time.Second, Say: s.say,
	}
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

// One fleet's worker ends with an error, then of a panic, and a third fleet's
// start panics before its loop runs: each is run again, and the other
// fleet's worker runs on, started once and never ended.
//
// What it costs when this fails: one fleet's fault takes every fleet's
// watch down with it, so no agent on the machine is woken or restarted.
func TestAFaultInOneFleetsWorkerEndsNoOther(t *testing.T) {
	t.Parallel()
	dir := isolate.TempDir(t)
	fleets := []spec.Fleet{fleetIn(t, dir, "a"), fleetIn(t, dir, "b"), fleetIn(t, dir, "c")}
	s := newSaid()
	var ran runs
	c := looping(func(ctx context.Context, f spec.Fleet) error {
		n := ran.add(f.Name)
		if f.Name == "a" && n == 1 {
			return errors.New("a fault")
		}
		if f.Name == "a" && n == 2 {
			panic("fleet a's worker panics")
		}
		<-ctx.Done()
		return nil
	}, func() ([]spec.Fleet, error) { return fleets, nil }, s)
	var panicked sync.Once
	c.Log = func(f spec.Fleet) (string, error) {
		if f.Name == "c" {
			panicked.Do(func() { panic("fleet c's start panics") })
		}
		return filepath.Join(dir, "logs", f.Name+".log"), nil
	}
	stop := inBackground(t, c)

	until(t, s, nil, "fleet a's error, its panic and its third start, and c's start again", func() bool {
		return s.has("a's loop ended: a fault") && s.has("a's loop ended: panicked") && s.count("a's loop starts") >= 3 && s.count("c's loop starts") >= 2
	})
	if !s.has("c's loop ended: its start panicked") {
		t.Errorf("fleet c's panic in the Engine is not said:\n%s", s)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "logs", "a.log")); !strings.Contains(string(b), "fleet a's worker panics") {
		t.Errorf("fleet a's panic is not in its log:\n%s", b)
	}
	if s.count("b's loop starts") != 1 || s.has("b's loop ended") {
		t.Fatalf("fleet b's worker was ended or run again:\n%s", s)
	}
	stop()
	if !s.has("b's loop is ended") {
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
// once more as it ends, and says that fleet's loop ended twice.
func TestAStopStartsNoWorkerAgain(t *testing.T) {
	t.Parallel()
	s := newSaid()
	var ran runs
	c := pool{Workers: looping(ran.stays, nil, s)}
	ctx, stop := context.WithCancel(t.Context())
	stop()
	acme := spec.Fleet{Name: "acme", File: "/srv/acme/skein.toml"}
	ended := make(chan struct{})
	close(ended)
	workers := map[string]*running{"acme": {fleet: acme, end: func() {}, done: ended}}
	c.match(ctx, workers, []spec.Fleet{acme}, make(chan struct{}, 1))
	if w, ok := workers["acme"]; ok {
		<-w.done
		t.Errorf("a stopped Run started acme's loop again:\n%s", s)
	}
}

// A fleet taken off the list has its worker ended and not run again, and
// one added has one started.
//
// What it costs when this fails: down leaves a fleet's watch running, or
// a started fleet gets none until the Engine starts again.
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
	var ran runs
	inBackground(t, looping(ran.stays, list, s))
	until(t, s, read, "fleet b's worker", func() bool { return ran.of("b") == 1 })

	d := fleetIn(t, dir, "d")
	mu.Lock()
	fleets, readings = []spec.Fleet{d}, 0
	mu.Unlock()
	until(t, s, read, "fleet d's worker, b's end and five of the list's readings", func() bool {
		mu.Lock()
		n := readings
		mu.Unlock()
		return ran.of("d") == 1 && s.has("b's loop is ended") && n >= 5
	})
	if got := ran.of("b"); got != 1 {
		t.Errorf("fleet b's worker ran again off the list: %d runs\n%s", got, s)
	}
}

// A fleet keeps its one worker as the Engine comes to keep it and lets it
// go: listed not kept, then kept with the same roster and an environment that
// comes to the same, then not kept with another roster and environment, as
// a Command from another shell has it, no worker ends and none starts. Kept
// from another environment, it has a new one.
//
// What it costs when this fails: a start or a send changes a fleet's
// worker for another, which cuts off the Command the first one applies.
func TestAFleetKeepsItsWorkerAsItIsKeptAndNot(t *testing.T) {
	t.Parallel()
	dir := isolate.TempDir(t)
	var ran runs
	tidy := fleetIn(t, dir, "tidy")
	tidy.Env = map[string]string{"GEN": "1", "SKEIN_TMUX": ""} // "" is what the caller has unset
	var mu sync.Mutex
	listed, readings := tidy, 0
	read := make(chan struct{}, 1)
	s := newSaid()
	inBackground(t, looping(ran.stays, func() ([]spec.Fleet, error) {
		mu.Lock()
		defer mu.Unlock()
		readings++
		select {
		case read <- struct{}{}:
		default:
		}
		return []spec.Fleet{listed}, nil
	}, s))
	until(t, s, read, "tidy's worker", func() bool { return ran.of("tidy") == 1 })
	kept := spec.Fleet{Name: "tidy", File: tidy.File, Env: map[string]string{"GEN": "1"}, Kept: true}
	for what, f := range map[string]spec.Fleet{
		"kept from the same shell":                          kept,
		"let go, and reached from another shell and folder": {Name: "tidy", File: filepath.Join(dir, "other", "skein.toml"), Env: map[string]string{"GEN": "2"}},
	} {
		mu.Lock()
		listed, readings = f, 0
		mu.Unlock()
		until(t, s, read, "five readings of the list", func() bool { mu.Lock(); defer mu.Unlock(); return readings >= 5 })
		if got := ran.of("tidy"); got != 1 || s.has("its loop ends") {
			t.Fatalf("%s: %d workers of tidy ran, want the one it had:\n%s", what, got, s)
		}
	}
	kept.Env = map[string]string{"GEN": "3"}
	mu.Lock()
	listed = kept
	mu.Unlock()
	until(t, s, read, "a worker in the new environment", func() bool { return ran.of("tidy") == 2 })
}

// A worker held after its ends while its fleet was not kept runs again once
// the fleet is kept, from the same shell too.
//
// What it costs when this fails: a start says the Engine keeps a fleet
// whose worker it never starts again.
func TestAHeldWorkerRunsAgainOnceItsFleetIsKept(t *testing.T) {
	t.Parallel()
	dir := isolate.TempDir(t)
	var ran runs
	tidy := fleetIn(t, dir, "tidy")
	var kept atomic.Bool
	read := make(chan struct{}, 1)
	s := newSaid()
	c := looping(ran.dies, func() ([]spec.Fleet, error) {
		select {
		case read <- struct{}{}:
		default:
		}
		f := tidy
		f.Kept = kept.Load()
		return []spec.Fleet{f}, nil
	}, s)
	c.Most, c.Window = 2, time.Hour
	inBackground(t, c)
	until(t, s, read, "tidy's worker held", func() bool { return s.count("held since") == 1 })
	kept.Store(true)
	until(t, s, read, "tidy's worker run again, and held again", func() bool { return ran.of("tidy") == 4 && s.count("held since") == 2 })
}

// A kept fleet's worker held after its ends runs again once the fleet is
// handed over again, which skein fleet start does.
//
// What it costs when this fails: a person starts a stopped fleet, is told it
// started, and its queued agents wait for good.
func TestAHeldWorkerRunsAgainOnceItsFleetIsHandedOverAgain(t *testing.T) {
	t.Parallel()
	dir := isolate.TempDir(t)
	var ran runs
	tidy := fleetIn(t, dir, "tidy")
	tidy.Kept = true
	var handed atomic.Int64
	read := make(chan struct{}, 1)
	s := newSaid()
	c := looping(ran.dies, func() ([]spec.Fleet, error) {
		select {
		case read <- struct{}{}:
		default:
		}
		f := tidy
		f.Handed = int(handed.Load())
		return []spec.Fleet{f}, nil
	}, s)
	c.Most, c.Window = 2, time.Hour
	inBackground(t, c)
	until(t, s, read, "tidy's worker held", func() bool { return s.count("held since") == 1 })
	handed.Add(1)
	until(t, s, read, "tidy's worker run again, and held again", func() bool { return ran.of("tidy") == 4 && s.count("held since") == 2 })
}

// A fleet's worker that ends at every start runs again after a pause that
// doubles with each end in the window, and once it has ended Most times
// in the window it is held, said once, and not run again before Run ends.
//
// What it costs when this fails: a worker that cannot run is started again
// every ten seconds for as long as the Engine runs, each start a first round
// of its fleet, and nobody is told it never stays up.
func TestAWorkerThatEndsAtEachStartIsHeldAfterMostWithGrowingPauses(t *testing.T) {
	t.Parallel()
	dir := isolate.TempDir(t)
	var ran runs
	fleets := []spec.Fleet{fleetIn(t, dir, "d")}
	s := newSaid()
	book := &spec.KeepingBook{}
	c := looping(ran.dies, func() ([]spec.Fleet, error) { return fleets, nil }, s)
	c.Keeping, c.Most, c.Window = book, 4, time.Hour
	stop := inBackground(t, c)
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
	if line := got[0].Say("a fault", time.Hour); !s.has(line) {
		t.Errorf("engine.log does not say what the call does, %q:\n%s", line, s)
	}
	stop() // a held worker waits only for its end: nothing more runs before it
	if s.count("held since") != 1 || !s.has("d's loop ended: a fault; held") || s.has("runs again in 160ms") || s.count("d's loop starts") != 4 || ran.of("d") != 4 {
		t.Errorf("held once after 4 runs, and %d runs:\n%s", ran.of("d"), s)
	}
}

// A fleet let go while its failed loop waits its pause is gone at once: the
// let-go is said, its loop does not run again, and the pause holds nothing, so
// another fleet starts and this one, listed again, does too.
//
// What it costs when this fails: a fleet a person took off the Engine starts
// agents again ten seconds later, or every fleet's hand-over waits out the
// pause of one that is broken.
func TestAFleetLetGoWhileItsFailedLoopWaits(t *testing.T) {
	t.Parallel()
	dir := isolate.TempDir(t)
	a, b := fleetIn(t, dir, "a"), fleetIn(t, dir, "b")
	var list atomic.Pointer[[]spec.Fleet]
	list.Store(&[]spec.Fleet{a})
	var ran runs
	s, book := newSaid(), &spec.KeepingBook{}
	c := looping(func(ctx context.Context, f spec.Fleet) error {
		if f.Name == "a" {
			return ran.dies(ctx, f)
		}
		return ran.stays(ctx, f)
	}, func() ([]spec.Fleet, error) { return *list.Load(), nil }, s)
	c.Keeping, c.Again = book, time.Hour // only a let-go ends the wait
	inBackground(t, c)
	until(t, s, nil, "a's loop waiting after its fault", func() bool { return s.has("a's loop ended: a fault; it runs again in 1h0m0s") })

	list.Store(&[]spec.Fleet{b})
	until(t, s, nil, "a let go and b started", func() bool {
		return s.has("a is off the list, or listed anew: its loop ends") && s.has("b's loop starts")
	})
	if got := book.All(); ran.of("a") != 1 || slices.ContainsFunc(got, func(k spec.Keeping) bool { return k.Fleet == "a" }) {
		t.Errorf("a ran %d times, want once and none after its let-go, and it is not kept: %+v\n%s", ran.of("a"), got, s)
	}

	list.Store(&[]spec.Fleet{b, a})
	until(t, s, nil, "a, listed again, started at once", func() bool { return s.count("a's loop starts") == 2 })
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
	var ran runs
	c := looping(ran.stays, func() ([]spec.Fleet, error) { mu.Lock(); defer mu.Unlock(); return fleets, nil }, s)
	c.Keeping, c.Most, c.Window = book, 4, time.Hour
	stop := inBackground(t, c)
	until(t, s, nil, "fleet d kept", func() bool { k := book.All(); return len(k) == 1 && k[0].State == spec.KeepingKept })
	mu.Lock()
	fleets = nil
	mu.Unlock()
	until(t, s, nil, "fleet d forgotten", func() bool { return len(book.All()) == 0 })
	stop()
}

// Each start of a fleet's worker is told before it runs, and each end, with
// how it ended, before that fleet's worker runs again: the Commands the ended
// one took are answered for it before another asks.
//
// What it costs when this fails: a worker that dies with a Command in hand
// leaves its caller waiting its whole bound, five minutes, for an answer no
// worker will send, or a person's start is refused as having no loop while
// the loop begins.
func TestEachEndOfAWorkerIsToldBeforeItRunsAgain(t *testing.T) {
	t.Parallel()
	dir := isolate.TempDir(t)
	acme := fleetIn(t, dir, "acme")
	s := newSaid()
	var mu sync.Mutex
	var ends []string
	var endsAtStart []int
	began := 0
	c := looping(func(context.Context, spec.Fleet) error {
		mu.Lock()
		defer mu.Unlock()
		endsAtStart = append(endsAtStart, len(ends))
		if began != len(endsAtStart) {
			t.Errorf("start %d of acme's worker runs with %d starts told", len(endsAtStart), began)
		}
		return errors.New("a fault")
	}, func() ([]spec.Fleet, error) { return []spec.Fleet{acme}, nil }, s)
	c.Began = func(spec.Fleet) {
		mu.Lock()
		defer mu.Unlock()
		began++
	}
	c.Ended = func(f spec.Fleet, why string) {
		mu.Lock()
		defer mu.Unlock()
		ends = append(ends, f.Name+": "+why)
	}
	stop := inBackground(t, c)
	until(t, s, nil, "acme's worker run three times", func() bool { return s.count("acme's loop starts") >= 3 })
	stop()
	mu.Lock()
	defer mu.Unlock()
	for i, n := range endsAtStart {
		if n != i {
			t.Errorf("start %d of acme's worker came after %d ends were told, want %d: %q", i+1, n, i, ends)
		}
	}
	if len(ends) < 2 || ends[0] != "acme: a fault" {
		t.Errorf("ends told %q, want each of acme's, a fault", ends)
	}
}

// A fleet has one worker at a time: read again and again with the same roster
// and environment it keeps the one it has, and listed anew with another
// environment it has the new one only once the old has returned.
//
// What it costs when this fails: two loops of one fleet run side by side, and
// both take its Commands, start its agents and sweep its records.
func TestAFleetHasOneWorkerAtATime(t *testing.T) {
	t.Parallel()
	var mu sync.Mutex
	f := fleetIn(t, isolate.TempDir(t), "a")
	f.Env, f.Kept = map[string]string{"GEN": "1"}, true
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
	var ran runs
	var alive, most atomic.Int32
	var gen atomic.Value              // the GEN of the loop that runs now
	second := make(chan struct{}, 10) // told by a loop that starts beside another
	inBackground(t, looping(func(ctx context.Context, f spec.Fleet) error {
		if n := alive.Add(1); n > most.Load() {
			most.Store(n)
		}
		if alive.Load() > 1 {
			second <- struct{}{}
		}
		defer alive.Add(-1)
		e, err := environ.From(ctx)
		if err != nil {
			return err
		}
		gen.Store(e.Get("GEN"))
		ran.add(f.Name)
		<-ctx.Done()
		select { // a pool that does not wait for this one starts another meanwhile
		case <-second:
		case <-time.After(100 * time.Millisecond):
		}
		return nil
	}, list, s))
	until(t, s, read, "the first worker", func() bool { return ran.of("a") == 1 })
	mu.Lock()
	readings = 0
	mu.Unlock()
	until(t, s, read, "ten readings of the same list", func() bool {
		mu.Lock()
		defer mu.Unlock()
		return readings >= 10
	})
	if got := ran.of("a"); got != 1 {
		t.Fatalf("the same list read again started a worker: %d runs\n%s", got, s)
	}
	for n := 2; n <= 4; n++ {
		mu.Lock()
		f.Env = map[string]string{"GEN": strconv.Itoa(n)}
		mu.Unlock()
		until(t, s, read, "a worker for the new environment", func() bool { return ran.of("a") == n })
		if got := gen.Load(); got != strconv.Itoa(n) {
			t.Errorf("worker %d runs with GEN %v", n, got)
		}
	}
	if got := most.Load(); got != 1 {
		t.Errorf("%d workers of one fleet ran at once:\n%s", got, s)
	}
}
