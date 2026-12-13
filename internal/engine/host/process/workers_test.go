package process

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/birdtable/go-testkit"
	"github.com/birdtable/go-testkit/fake"

	"github.com/birdtable/skein/internal/engine/host/door"
	"github.com/birdtable/skein/internal/kernel/spec"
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
// was told after a minute.
func (s *told) until(t *testing.T, what string, ok func() bool) {
	t.Helper()
	deadline := time.After(time.Minute)
	for !ok() {
		s.mu.Lock()
		next := s.changed
		s.mu.Unlock()
		select {
		case <-next:
		case <-deadline:
			t.Fatalf("%s did not come within a minute; told:\n%s", what, s)
		}
	}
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
// has its worker ended, and the engine's stop ends the rest.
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
		Every:   20 * time.Millisecond, Again: 20 * time.Millisecond, Grace: 10 * time.Second,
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

// Skein Web runs beside the fleets' workers as a process of its own, with
// no fleet owned: one that ends is run again after its pause, and the
// engine's stop ends it. A program that is no full path is refused before
// anything listens.
//
// What it costs when this fails: the machine's page is down until someone
// runs it by hand, or outlives the Engine that served it.
func TestSkeinWebRunsBesideTheWorkersAndEndsAtTheStop(t *testing.T) {
	t.Parallel()
	dir := testkit.ShortDir(t)
	runs := filepath.Join(dir, "runs")
	program := fake.Program(t, dir, "web", fake.AppendArgs(runs), fake.Sleep(time.Hour))
	page := spec.Fleet{Name: "Skein Web", File: filepath.Join(dir, "web.log")}
	web := spec.Workers{
		Program: program,
		Args:    func(spec.Fleet) []string { return []string{"engine", "web"} },
		Env:     func(spec.Fleet) []string { return testkit.Clean(os.Environ()) },
		Fleets:  func() ([]spec.Fleet, error) { return []spec.Fleet{page}, nil },
		Every:   20 * time.Millisecond, Again: 20 * time.Millisecond, Grace: 10 * time.Second,
	}
	s := newTold()
	web.Say = s.say
	_, stop := engine(t, Config{Web: web})
	s.until(t, "Skein Web's start", func() bool { return s.count("Skein Web's worker starts") > 0 })
	for deadline := time.After(time.Minute); ; {
		// The program opens the file before it writes its line, so the
		// file's existence is not its having run: wait for the line.
		if b, err := os.ReadFile(runs); err == nil && strings.TrimSpace(string(b)) == "engine web" {
			break // the program has run
		}
		select {
		case <-deadline:
			t.Fatalf("Skein Web's program did not run within a minute:\n%s", s)
		case <-time.After(10 * time.Millisecond):
		}
	}
	if err := stop(); err != nil {
		t.Fatalf("the stop: %v", err)
	}
	if s.count("Skein Web's worker is ended") != 1 || s.count("Skein Web's worker starts") != 1 {
		t.Errorf("Skein Web, started once and ended at the stop:\n%s", s)
	}
	if b, err := os.ReadFile(runs); err != nil || strings.TrimSpace(string(b)) != "engine web" {
		t.Errorf("Skein Web ran %q, %v; want engine web", b, err)
	}

	web.Program = "web"
	if err := Run(t.Context(), Config{Folder: filepath.Join(testkit.ShortDir(t), door.Folder), Web: web}); err == nil || !strings.Contains(err.Error(), "Skein Web can't run") {
		t.Errorf("a program that is no full path: %v", err)
	}
}
