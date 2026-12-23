package process

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/birdtable/go-testkit"
	"github.com/birdtable/go-testkit/fake"

	"github.com/birdtable/skein/internal/engine/host/door"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// told is what a Run told its Say, with a signal on each line.
type told struct {
	mu      sync.Mutex
	lines   []string
	changed chan struct{}
}

func newTold() *told { return &told{changed: make(chan struct{})} }

func (s *told) say(format string, a ...any) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.lines = append(s.lines, fmt.Sprintf(format, a...))
	close(s.changed)
	s.changed = make(chan struct{})
}

func (s *told) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return strings.Join(s.lines, "\n")
}

// count is how many lines hold part.
func (s *told) count(part string) int {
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

// until waits for ok, read again at each line told, failing t with what
// was told after a minute. The signal of the next line is taken before ok is
// read, so a line told while ok reads wakes it: taken after, it is the signal
// of the line after that one.
func (s *told) until(t *testing.T, what string, ok func() bool) {
	t.Helper()
	deadline := time.After(time.Minute)
	for {
		s.mu.Lock()
		next := s.changed
		s.mu.Unlock()
		if ok() {
			return
		}
		select {
		case <-next:
		case <-deadline:
			t.Fatalf("%s did not come within a minute; told:\n%s", what, s)
		}
	}
}

// A line told after until reads what it waits for, and before it waits,
// wakes it to read again.
//
// What it costs when this fails: a test of the workers waits its whole
// minute and fails for a line it was not woken by (a fleet held, and nothing
// told after), though the workers did right.
func TestToldUntilWakesForALineToldWhileItReads(t *testing.T) {
	t.Parallel()
	s := newTold()
	reads := 0
	s.until(t, "the read after a line told while it read", func() bool {
		reads++
		if reads == 1 {
			s.say("told after the read, before the wait")
			return false
		}
		return true
	})
}

// engine runs an engine with c in a short folder of its own until the
// test ends, and waits until it listens: its socket's path and the stop,
// after which Run's error is read.
func engine(t *testing.T, c Config) (addr string, stop func() error) {
	t.Helper()
	if c.Folder == "" {
		c.Folder = filepath.Join(testkit.ShortDir(t), door.Folder)
	}
	ctx, cancel := context.WithCancel(t.Context())
	heard := make(chan string, 1)
	ended := make(chan error, 1)
	c.Listening = func(a string) { heard <- a }
	go func() { ended <- Run(ctx, c) }()
	select {
	case addr = <-heard:
	case err := <-ended:
		cancel()
		if errors.Is(err, door.ErrNotHere) {
			t.Skip("this system has no Unix socket, and the door says so") //nolint:forbidigo // tests.admission.5: Windows has no Unix socket; the refusal is what it gives
		}
		t.Fatalf("Run returned before it listened: %v", err)
	case <-time.After(time.Minute):
		cancel()
		t.Fatal("Run did not listen within a minute")
	}
	var once sync.Once
	var err error
	stop = func() error {
		once.Do(func() { cancel(); err = <-ended })
		return err
	}
	t.Cleanup(func() { _ = stop() })
	return addr, stop
}

// owns asks the engine at addr to own name, its roster file, and fails t
// unless it does.
func owns(t *testing.T, addr, name, file string) {
	t.Helper()
	var v spec.EngineFleets
	if code := ask(t, addr, door.OwnPath, fmt.Sprintf(`{"contract":%d,"name":%q,"file":%q}`, spec.DoorVersion, name, file), &v); code != http.StatusOK {
		t.Fatalf("own %s: %d", name, code)
	}
}

// Each fleet the engine owns has a worker of its own: a worker that fails
// every time it runs is run again after its pause, and the other fleet's
// worker runs on, started once, while the engine answers; a fleet let go
// has its worker ended, and the engine's stop ends the rest. The list is
// read again after an hour, so each is the wake of the owning and of the
// letting go.
//
// What it costs when this fails: one fleet's broken worker stops every
// other fleet's rounds, or a fleet let go goes on running.
func TestAFaultInOneFleetsWorkerEndsNoOther(t *testing.T) {
	t.Parallel()
	dir := testkit.ShortDir(t)
	runs := filepath.Join(dir, "runs")
	program := fake.Program(t, dir, "worker", fake.AppendArgs(runs),
		fake.When("broken", fake.Err("panic: the broken fleet's worker panics\n"), fake.Exit(2)),
		fake.Sleep(time.Hour))
	s := newTold()
	addr, stop := engine(t, Config{Workers: spec.Workers{
		Program: program,
		Args:    func(f spec.Fleet) []string { return []string{f.Name} },
		Env:     func(spec.Fleet) []string { return testkit.Clean(os.Environ()) },
		Every:   time.Hour, Again: 20 * time.Millisecond, Grace: 10 * time.Second,
		Say: s.say,
	}})
	file := roster(t, "skein.toml")
	owns(t, addr, "broken", file)
	owns(t, addr, "acme", file)

	s.until(t, "the broken fleet's worker run three times", func() bool { return s.count("broken's worker ended: exit 2") >= 3 })
	if n := s.count("acme's worker starts"); n != 1 {
		t.Errorf("acme's worker started %d times while the broken one failed, want once:\n%s", n, s)
	}
	if n := s.count("acme's worker ended"); n != 0 {
		t.Errorf("acme's worker ended while the broken one failed:\n%s", s)
	}
	var up spec.EngineUp
	if code := ask(t, addr, door.UpPath, "", &up); code != http.StatusOK {
		t.Errorf("the engine, while a worker fails: %d", code)
	}

	var left spec.EngineFleets
	if code := ask(t, addr, door.LetGoPath, fmt.Sprintf(`{"contract":%d,"name":"broken"}`, spec.DoorVersion), &left); code != http.StatusOK || len(left.Fleets) != 1 {
		t.Fatalf("let broken go: %d %+v", code, left)
	}
	s.until(t, "the broken fleet's worker kept from running again", func() bool {
		return s.count("broken is off the list") > 0
	})
	if err := stop(); err != nil {
		t.Fatalf("the stop: %v", err)
	}
	if s.count("acme's worker is ended") != 1 {
		t.Errorf("the stop did not end acme's worker:\n%s", s)
	}
}

// The fleets the engine owns are kept in its list: a new engine owns each
// fleet the list names before it listens, a listed fleet whose roster is
// gone is said and left on the list, and a fleet let go is taken off it.
//
// What it costs when this fails: a restart, a login or a crash, leaves
// every fleet with no engine to own it, and no worker.
func TestARestartOwnsTheFleetsTheListNames(t *testing.T) {
	t.Parallel()
	dir := testkit.ShortDir(t)
	list := &heldList{}
	acme, gone := roster(t, "skein.toml"), filepath.Join(dir, "gone", "skein.toml")
	if _, err := list.Hand(t.Context(), spec.Fleet{Name: "tidy", File: gone}); err != nil {
		t.Fatal(err)
	}

	addr, stop := engine(t, Config{List: list})
	owns(t, addr, "acme", acme)
	if err := stop(); err != nil {
		t.Fatalf("the first engine's stop: %v", err)
	}

	s := newTold()
	addr, _ = engine(t, Config{List: list, Say: s.say})
	var owned spec.EngineFleets
	if code := ask(t, addr, door.FleetsPath, "", &owned); code != http.StatusOK || len(owned.Fleets) != 1 || owned.Fleets[0].Name != "acme" || owned.Fleets[0].File != acme {
		t.Errorf("the new engine owns %d %+v, want acme alone", code, owned)
	}
	if s.count("tidy is on the list of fleets this engine owns, and is not owned") != 1 {
		t.Errorf("tidy, whose roster is gone, was not said:\n%s", s)
	}
	var left spec.EngineFleets
	if code := ask(t, addr, door.LetGoPath, fmt.Sprintf(`{"contract":%d,"name":"acme"}`, spec.DoorVersion), &left); code != http.StatusOK {
		t.Fatalf("let acme go: %d %+v", code, left)
	}
	listed, err := list.Read(t.Context())
	if err != nil || len(listed) != 1 || listed[0].Name != "tidy" {
		t.Errorf("the list after acme was let go: %+v %v, want tidy alone", listed, err)
	}
}

// readList is a list that tells read each time it is read.
type readList struct {
	*heldList
	read chan struct{}
}

func (l readList) Read(ctx context.Context) ([]spec.Fleet, error) {
	select {
	case l.read <- struct{}{}:
	default:
	}
	return l.heldList.Read(ctx)
}

// A fleet held after its worker's ends has its worker again, its ends
// counted anew, once it is handed over again as it was; the other fleet's
// worker runs on. A hand-over of a fleet that is not held, and a reading of
// the list, start nothing, now or once it is held.
//
// What it costs when this fails: up --apply --watch says a fleet is handed
// over and its worker never runs, or a crash loop is never held.
func TestAHeldFleetHandedOverAgainHasItsWorkerAgain(t *testing.T) {
	t.Parallel()
	dir := isolate.TempDir(t)
	s := newTold()
	fl := NewFleets(time.Now)
	list := readList{&heldList{}, make(chan struct{}, 1)}
	readings := func() { // the workers matched to the list, whole, since the call
		t.Helper()
		for range 3 {
			select {
			case <-list.read:
			case <-time.After(time.Minute):
				t.Fatal("the list was not read within a minute")
			}
		}
	}
	end := make(chan struct{})
	ctx, stop := context.WithCancel(t.Context())
	ended := runWorkers(ctx, Config{List: list, Workers: spec.Workers{
		Inside: func(ctx context.Context, f spec.Fleet) error {
			if f.Name == "tidy" {
				<-ctx.Done()
				return nil
			}
			select {
			case <-end:
			case <-ctx.Done():
			}
			return nil
		},
		Env:   func(spec.Fleet) []string { return nil },
		Every: 20 * time.Millisecond, Again: time.Millisecond, Grace: 10 * time.Second, Say: s.say,
		Most: 2, Window: time.Hour,
	}}, fl, func(string, string) {})
	t.Cleanup(func() {
		stop()
		if err := <-ended; err != nil {
			t.Errorf("the workers' end: %v", err)
		}
	})
	own := func(name string) {
		t.Helper()
		f := spec.Fleet{Name: name, File: filepath.Join(dir, name+".toml")}
		if _, err := list.Hand(t.Context(), f); err != nil { // the Engine's own list, as it keeps a fleet owned
			t.Fatal(err)
		}
		if _, err := fl.Own(f); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"acme", "tidy"} {
		if err := os.WriteFile(filepath.Join(dir, name+".toml"), []byte("[project]\nname = \""+name+"\"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		own(name)
	}
	starts := func(name string) int { return s.count(name + "'s worker starts") }
	s.until(t, "both workers", func() bool { return starts("acme") == 1 && starts("tidy") == 1 })

	own("acme") // it runs: nothing to start again
	readings()
	close(end)
	s.until(t, "acme held", func() bool { return s.count("held since") == 1 })
	readings()
	if got := starts("acme"); got != 2 {
		t.Fatalf("acme's worker started %d times before a hand-over of it held, want 2:\n%s", got, s)
	}

	own("acme")
	s.until(t, "acme's worker again, and held again", func() bool { return starts("acme") == 4 && s.count("held since") == 2 })
	readings()
	if a, b := starts("acme"), starts("tidy"); a != 4 || b != 1 {
		t.Errorf("acme's worker started %d times and tidy's %d, want 4 and 1:\n%s", a, b, s)
	}
}

// A fleet nobody handed over that is sent a Command a minute, each from a
// shell of its own, has the worker its first Command started, for as long as
// they come: the workers are read again after each, and none is started or
// ended.
//
// What it costs when this fails: each Command of such a fleet starts a
// worker, seconds of the machine each, and ends the one still at the last.
func TestCommandsOverManyMinutesStartOneWorker(t *testing.T) {
	t.Parallel()
	dir, tidy := isolate.TempDir(t), roster(t, "tidy.toml")
	var minutes atomic.Int64
	began := time.Date(2026, 12, 22, 9, 0, 0, 0, time.UTC)
	fl := NewFleets(func() time.Time { return began.Add(time.Duration(minutes.Load()) * time.Minute) })
	s, list := newTold(), readList{&heldList{}, make(chan struct{}, 1)}
	ctx, stop := context.WithCancel(t.Context())
	ended := runWorkers(ctx, Config{List: list, Workers: spec.Workers{
		Program: fake.Program(t, dir, "worker", fake.Sleep(time.Hour)),
		Args:    func(f spec.Fleet) []string { return []string{f.Name} },
		Env:     func(spec.Fleet) []string { return testkit.Clean(os.Environ()) },
		Every:   10 * time.Millisecond, Again: 10 * time.Millisecond, Grace: 10 * time.Second, Say: s.say,
	}}, fl, func(string, string) {})
	t.Cleanup(func() {
		stop()
		if err := <-ended; err != nil {
			t.Errorf("the workers' end: %v", err)
		}
	})
	one := func(when string) {
		t.Helper()
		if starts, ends := s.count("tidy's worker starts"), s.count("its worker ends"); starts > 1 || ends != 0 {
			t.Fatalf("%s: %d workers started and %d ended, want one started:\n%s", when, starts, ends, s)
		}
	}
	for minute := range 15 {
		minutes.Store(int64(minute))
		if err := fl.Reach("tidy", tidy, map[string]string{"SHELL_OF": strconv.Itoa(minute)}); err != nil {
			t.Fatalf("minute %d: %v", minute, err)
		}
		for range 3 { // the reading told before the Command, one after it, and that one matched
			select {
			case <-list.read:
			case <-time.After(time.Minute):
				t.Fatalf("minute %d: the list was not read within a minute", minute)
			}
			one("minute " + strconv.Itoa(minute))
		}
	}
	s.until(t, "tidy's worker", func() bool { return s.count("tidy's worker starts") > 0 })
	one("after the last")
}

// The workers are matched to the fleets as each is owned and let go, with
// an hour between readings and no door: the wake is the engine's own.
//
// What it costs when this fails: a fleet handed to the Engine waits for the
// next reading to have its worker, and one let go runs on until it.
func TestTheWorkersFollowTheFleetsAsTheyMove(t *testing.T) {
	t.Parallel()
	dir := isolate.TempDir(t)
	s := newTold()
	fl := NewFleets(time.Now)
	ctx, stop := context.WithCancel(t.Context())
	ended := runWorkers(ctx, Config{Workers: spec.Workers{
		Program: fake.Program(t, dir, "worker", fake.Sleep(time.Hour)),
		Args:    func(f spec.Fleet) []string { return []string{f.Name} },
		Env:     func(spec.Fleet) []string { return testkit.Clean(os.Environ()) },
		Every:   time.Hour, Again: time.Hour, Grace: 10 * time.Second, Say: s.say,
	}}, fl, func(string, string) {})
	t.Cleanup(func() {
		stop()
		if err := <-ended; err != nil {
			t.Errorf("the workers' end: %v", err)
		}
	})
	for _, name := range []string{"acme", "tidy"} { // tidy after acme's worker started, so past the first reading
		file := filepath.Join(dir, name+".toml")
		if err := os.WriteFile(file, []byte("[project]\nname = \""+name+"\"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := fl.Own(spec.Fleet{Name: name, File: file}); err != nil {
			t.Fatal(err)
		}
		s.until(t, name+"'s worker, owned", func() bool { return s.count(name+"'s worker starts") == 1 })
	}
	if _, err := fl.LetGo("acme"); err != nil {
		t.Fatal(err)
	}
	s.until(t, "acme's worker ended, let go", func() bool { return s.count("acme's worker is ended") == 1 })
	if s.count("tidy's worker is ended") != 0 {
		t.Errorf("tidy's worker ended with acme's:\n%s", s)
	}
}
