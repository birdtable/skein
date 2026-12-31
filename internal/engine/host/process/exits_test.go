package process

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// boundDB is a fleet's database that keeps bindings and says each session's
// end it is told, in ends.
type boundDB struct {
	fleetDB
	mu    sync.Mutex
	bound []spec.Binding
	ends  chan string
}

func (d *boundDB) Bindings(context.Context, string) ([]spec.Binding, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return slices.Clone(d.bound), nil
}

func (d *boundDB) EndSession(_ context.Context, project, agent, session string, _ time.Time) error {
	d.ends <- project + " " + agent + " " + session
	return nil
}

// bind puts agent's binding, in place of the one it has.
func (d *boundDB) bind(agent, session string, pid int, start string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.bound = slices.DeleteFunc(d.bound, func(b spec.Binding) bool { return b.Agent == agent })
	b := spec.Binding{Project: "acme", Agent: agent, SessionID: session, PIDStart: start}
	if pid != 0 {
		b.PID = &pid
	}
	d.bound = append(d.bound, b)
}

// madeWatch is a watch of made-up processes: those in runs, each by its
// start, are live, and each watched is said in adds.
type madeWatch struct {
	mu   sync.Mutex
	runs map[int]string
	adds chan string
	out  chan spec.ProcExit
}

func (w *madeWatch) Watch(pid int, start string) (bool, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.adds <- fmt.Sprint(pid, " ", start)
	return w.runs[pid] == start, nil
}

func (w *madeWatch) Exits() <-chan spec.ProcExit { return w.out }
func (w *madeWatch) Err() error                  { return errors.New("the watch broke") }

// run has pid run from start.
func (w *madeWatch) run(pid int, start string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.runs[pid] = start
}

// await is what c gives, within a bound that only a hang reaches.
func await(t *testing.T, c <-chan string, what string) string {
	t.Helper()
	select {
	case s := <-c:
		return s
	case <-time.After(10 * time.Second):
		t.Fatalf("no %s in 10 s", what)
		return ""
	}
}

// watching runs the watch of w over acme, db its database, until the test
// ends, and is its fleets and what it said once it has stopped.
func watching(t *testing.T, db *boundDB, w *madeWatch, with func(*Fleets)) (*Fleets, func() []string) {
	t.Helper()
	fl := NewFleets(time.Now)
	fl.stream = &toldStream{}
	fl.dbs["acme"] = db
	if with != nil {
		with(fl)
	}
	var said []string
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() {
		defer close(done)
		fl.watchExits(ctx, Config{Exits: func(context.Context) (spec.ExitWatch, error) { return w, nil },
			Say: func(format string, a ...any) { said = append(said, fmt.Sprintf(format, a...)) }}, time.Now)
	}()
	stop := func() []string { cancel(); <-done; return said }
	t.Cleanup(func() { stop() })
	return fl, stop
}

func newBound() (*boundDB, *madeWatch) {
	return &boundDB{ends: make(chan string, 16)}, &madeWatch{runs: map[int]string{}, adds: make(chan string, 16), out: make(chan spec.ProcExit)}
}

// The end of a session's process is kept for the agent bound to it as the
// system tells it, with no round and no clock between: of a session there
// as the engine starts, and of one its start's commit tells of. One that
// ended while the engine was down is kept as the engine starts, once. The
// end of a process its session has left, resumed in another, is nobody's,
// and a binding with no pid or no start is never watched.
//
// What it costs when this fails: a crashed agent holds its place under the
// cap until the next round; or one that was resumed reads as stopped while
// it works.
func TestASessionsProcessEndingIsKeptForItsAgent(t *testing.T) {
	t.Parallel()
	db, w := newBound()
	db.bind("hub", "s-hub", 11, "a")
	db.bind("gone", "s-gone", 12, "b") // ended while the engine was down
	db.bind("no-pid", "s-1", 0, "c")
	db.bind("no-start", "s-2", 13, "")
	w.run(11, "a")
	fl, stop := watching(t, db, w, nil)
	if got := await(t, db.ends, "end of a session gone at the start"); got != "acme gone s-gone" {
		t.Errorf("kept %q, want gone's", got)
	}
	added := []string{await(t, w.adds, "watch"), await(t, w.adds, "watch")}
	if slices.Sort(added); strings.Join(added, ",") != "11 a,12 b" {
		t.Errorf("watched %v, want hub's and gone's processes alone", added)
	}

	w.run(14, "d")
	db.bind("builder-1", "s-b1", 14, "d")
	fl.stream.Moved("acme", []spec.Moved{{Table: spec.MovedEvents, Agent: "builder-1", What: spec.SpoolSessionStart}})
	if got := await(t, w.adds, "watch of a session started since"); got != "14 d" {
		t.Errorf("watched %q, want builder-1's process", got)
	}
	w.out <- spec.ProcExit{PID: 14, Start: "d"}
	if got := await(t, db.ends, "end told by the system"); got != "acme builder-1 s-b1" {
		t.Errorf("kept %q, want builder-1's", got)
	}

	w.run(15, "e")
	db.bind("hub", "s-hub", 15, "e") // resumed in a new process
	w.out <- spec.ProcExit{PID: 11, Start: "a"}
	if got := await(t, w.adds, "watch of the resumed session's process"); got != "15 e" {
		t.Errorf("watched %q, want hub's new process", got)
	}
	w.out <- spec.ProcExit{PID: 15, Start: "e"}
	if got := await(t, db.ends, "end of the resumed session"); got != "acme hub s-hub" {
		t.Errorf("kept %q, want hub's", got)
	}
	if said := stop(); len(said) != 0 {
		t.Errorf("it said %q, want nothing", said)
	}
	if len(db.ends) != 0 || len(w.adds) != 0 {
		t.Errorf("%d more ends kept and %d more processes watched, want none", len(db.ends), len(w.adds))
	}
}

// What the fleet's hooks kept unsent is taken in before an end is kept, so
// a session resumed in a new process while the engine was down is not ended
// by its old one.
//
// What it costs when this fails: every agent that restarted while the
// engine was down reads as stopped while it works.
func TestAnEndIsReadAfterWhatTheHooksKeptUnsent(t *testing.T) {
	t.Parallel()
	db, w := newBound()
	db.bind("hub", "s-hub", 11, "a") // ended while the engine was down
	w.run(12, "b")
	_, stop := watching(t, db, w, func(fl *Fleets) {
		fl.takeFleet = func(string, func(spec.SpoolEvent, []byte) error) error {
			db.bind("hub", "s-hub", 12, "b") // the start its hook kept
			return nil
		}
	})
	if got := await(t, w.adds, "watch"); got != "12 b" {
		t.Errorf("watched %q, want the process of the start taken in", got)
	}
	stop()
	if len(db.ends) != 0 {
		t.Errorf("kept the end of %q, which runs", <-db.ends)
	}
}

// A system that gives no notice, and a watch that breaks, are each said
// once, and the engine goes on: the round sees the ends.
func TestAWatchThatCannotRunIsSaid(t *testing.T) {
	t.Parallel()
	var said []string
	say := func(format string, a ...any) { said = append(said, fmt.Sprintf(format, a...)) }
	NewFleets(time.Now).watchExits(t.Context(), Config{Say: say, Exits: func(context.Context) (spec.ExitWatch, error) {
		return nil, errors.ErrUnsupported
	}}, time.Now)
	_, w := newBound()
	close(w.out)
	NewFleets(time.Now).watchExits(t.Context(), Config{Say: say, Exits: func(context.Context) (spec.ExitWatch, error) { return w, nil }}, time.Now)
	want := []string{
		"a session that crashes is seen at the next round, not at once: unsupported operation",
		"a session that crashes is seen at the next round from now on, not at once: the watch broke",
	}
	if !slices.Equal(said, want) {
		t.Errorf("said %q, want %q", said, want)
	}
}

// Where a restore replaced a fleet's database, its bindings are read again and
// their processes watched. The machine's database holds no binding, so the
// word that it was replaced has none read.
//
// What it costs when this fails: the crash of an agent bound in the restored
// database is seen a round late, or the Engine's log names a fleet nobody has.
func TestARestoredFleetsProcessesAreWatched(t *testing.T) {
	t.Parallel()
	db, w := newBound()
	db.bind("hub", "s-hub", 11, "a")
	w.run(11, "a")
	fl, stop := watching(t, db, w, nil)
	await(t, w.adds, "watch as the engine starts")
	fl.heard(spec.Moved{What: spec.MovedReplaced})
	w.run(12, "b")
	db.bind("builder-1", "s-b1", 12, "b")
	fl.heard(spec.Moved{Project: "acme", What: spec.MovedReplaced})
	if got := await(t, w.adds, "watch of a process the restored database names"); got != "12 b" {
		t.Errorf("watched %q, want builder-1's process", got)
	}
	if said := stop(); len(said) != 0 {
		t.Errorf("it said %q, want nothing", said)
	}
}
