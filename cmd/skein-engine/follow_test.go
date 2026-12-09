package main

import (
	"bufio"
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/birdtable/go-testkit"
	"github.com/birdtable/go-testkit/fake"

	"github.com/birdtable/skein/internal/adapters/engineclient"
	appengine "github.com/birdtable/skein/internal/app/engine"
	"github.com/birdtable/skein/internal/engine/host/door"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// standIn is the skein the built program runs as a fleet's worker: a
// stand-in that runs until it is ended, put beside the build once; for a
// roster in a folder called ends-at-once, it ends at once with 0, as a
// worker whose skein was replaced does.
var standIn sync.Once //nolint:gochecknoglobals // the build is one per process, and so is what is beside it

// lines is what a running program says on its error stream, a line at a
// time, read as it comes.
type lines struct {
	mu      sync.Mutex
	said    []string
	changed chan struct{} // closed at each new line
}

func newLines() *lines { return &lines{changed: make(chan struct{})} }

func (l *lines) read(s *bufio.Scanner) {
	for s.Scan() {
		l.mu.Lock()
		l.said = append(l.said, s.Text())
		close(l.changed)
		l.changed = make(chan struct{})
		l.mu.Unlock()
	}
}

func (l *lines) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return strings.Join(l.said, "\n")
}

// until waits, up to 20 s, for the program to have said part.
func (l *lines) until(t *testing.T, what, part string) {
	t.Helper()
	l.untilCount(t, what, part, 1)
}

// untilCount waits, up to 20 s, for the program to have said part n times.
func (l *lines) untilCount(t *testing.T, what, part string, n int) {
	t.Helper()
	limit := time.NewTimer(20 * time.Second)
	defer limit.Stop()
	for {
		l.mu.Lock()
		out, changed := strings.Join(l.said, "\n"), l.changed
		l.mu.Unlock()
		if strings.Count(out, part) >= n {
			return
		}
		select {
		case <-changed:
		case <-limit.C:
			t.Fatalf("%s: it never said %q %d times:\n%s", what, part, n, out)
		}
	}
}

// A running skein-engine follows its list: a fleet put on it while it
// runs is owned and its worker starts, and runs; taken off, it is let go
// and its worker is ended, and does not start again by the time a fleet
// put on the list after it has its worker started. The list is handed and
// taken through the Engine's door, as up --apply --watch and down do, so
// this is the Engine taking a fleet and giving one back with no restart.
//
// What it costs when this fails: up hands a fleet to the Engine and its
// watch never runs until the next login, or down takes one off and its
// rounds go on.
func TestARunningEngineFollowsItsList(t *testing.T) {
	t.Parallel()
	said, list, home, ctx := following(t)
	hand := func(name string) {
		t.Helper()
		roster := filepath.Join(testkit.ShortDir(t), "skein.toml")
		if err := os.WriteFile(roster, []byte("[project]\nname = \""+name+"\"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := list.Hand(ctx, spec.Fleet{Name: name, File: roster, Env: map[string]string{"HOME": home}}); err != nil {
			t.Fatal(err)
		}
	}
	hand("acme")
	said.until(t, "a fleet put on the list", "acme's worker starts")
	if _, err := list.Take(ctx, "acme"); err != nil {
		t.Fatal(err)
	}
	said.until(t, "a fleet taken off the list", "acme's worker is ended")
	hand("tidy") // owned at a later reading of the list than acme's let-go
	said.until(t, "a second fleet put on the list", "tidy's worker starts")
	out := said.String()
	if strings.Contains(out, "acme's worker ended") {
		t.Errorf("a fleet put on the list is not owned, or its worker did not run until it was ended:\n%s", out)
	}
	if !strings.Contains(out, "acme is off the list, or listed anew: its worker ends") || strings.Count(out, "acme's worker starts") != 1 {
		t.Errorf("a fleet taken off the list is not let go, or its worker runs again:\n%s", out)
	}
}

// A fleet's worker that ends with 0, as one whose skein was replaced does,
// is run again by the running skein-engine, after its pause, while its
// fleet is listed: the new skein's worker takes the fleet's rounds.
//
// What it costs when this fails: after an upgrade each worker ends for
// its new skein and none runs again, so no fleet has its rounds until the
// Engine restarts.
func TestAWorkerThatEndsIsRunAgain(t *testing.T) {
	t.Parallel()
	said, list, home, ctx := following(t)
	roster := filepath.Join(testkit.ShortDir(t), "ends-at-once", "skein.toml")
	if err := os.MkdirAll(filepath.Dir(roster), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(roster, []byte("[project]\nname = \"acme\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := list.Hand(ctx, spec.Fleet{Name: "acme", File: roster, Env: map[string]string{"HOME": home}}); err != nil {
		t.Fatal(err)
	}
	said.until(t, "a worker that ended", "acme's worker ended: ")
	said.untilCount(t, "a worker that ended, after its pause", "acme's worker starts", 2)
}

// following is a running skein-engine, its stand-in skein beside it, that
// t ends: what it says, its list of fleets, its home, and t's deadline.
func following(t *testing.T) (*lines, spec.FleetList, string, context.Context) {
	t.Helper()
	standIn.Do(func() {
		fake.Program(t, filepath.Dir(program.Path()), standInName(), fake.When("*ends-at-once*"), fake.Sleep(10*time.Minute))
	})
	b, home := built(t)
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	t.Cleanup(cancel)
	p, err := b.Start(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = p.Interrupt(); p.Wait() })
	s := bufio.NewScanner(p.Stderr())
	if !s.Scan() || !strings.Contains(s.Text(), "skein-engine: listening at ") {
		r := p.Wait()
		if r.Code == 1 && (strings.Contains(r.Stderr, door.ErrNotHere.Error()) || strings.Contains(r.Stderr, "built without cgo")) {
			t.Skipf("it can't start on this system, and said why: %s", r.Stderr) //nolint:forbidigo // tests.admission.5: a system without a Unix socket or cgo refuses the start, and its line is what this holds
		}
		t.Fatalf("a bare start: code %d, and no listening line:\n%s", r.Code, r.Out())
	}
	said := newLines()
	go said.read(s)
	return said, appengine.DoorList(engineclient.AtSocket(filepath.Join(home, "s", "skein"))), home, ctx
}

// standInName is the stand-in's name: skein, as beside names it, with no
// extension, which fake.Program adds where the system needs one.
func standInName() string {
	return strings.TrimSuffix(filepath.Base(beside(program.Path())), filepath.Ext(program.Path()))
}
