//go:build cgo

package main

// A write from one end to the other with a kill, or a hang, at each step of
// it: of skein-database, which is started again, and of the Engine that asks.
// What is killed is a child of this test binary, at a step it prints and
// stands still at. A kill inside the write's own transaction is the store's
// test (TestAKilledWriterKeepsWhatCommittedAndNothingOfItsOpenWrite).

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/birdtable/go-files/lock"
	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/adapters/databaseclient"
	"github.com/birdtable/skein/internal/adapters/dirs"
	"github.com/birdtable/skein/internal/database/process"
	"github.com/birdtable/skein/internal/database/store"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/spec"
)

const (
	acme      = "fleet-acme"
	ofMachine = "machine" // the machine's database, which counts the sends
	theCall   = "the-guarded-call"
	ownAction = "test-wrote"

	stepOpened  = "opened the database, and granted nothing"
	stepGranted = "granted the Engine its writes, and made none"
	received    = "received, not stored: "
	stored      = "stored, not answered: "

	// tryWait is how long the test's Engine waits for one answer. A try that
	// takes longer is sent again, so a slow machine fails nothing.
	tryWait = 3 * time.Second
)

// writeSteps are the steps of the test's writes at which skein-database
// stops, in order. A write answered and the next one not stored is the next
// one received.
func writeSteps() []string {
	steps := []string{stepOpened, stepGranted}
	for _, name := range []string{"PutDecision", "CountSend", "SealLine"} {
		steps = append(steps, received+name, stored+name)
	}
	return steps
}

// A stepping is a fleet's database that says each step of a write to at,
// which may keep it there.
type stepping struct {
	*store.Writer
	at       func(step string)
	unclosed *unclosed
}

// unclosed is a database a case orders to lose its file to a close that
// never returned: met, where not nil, is that the order was met.
type unclosed struct {
	met  *atomic.Bool
	tell atomic.Pointer[func(error)]
	lost atomic.Bool
}

// TellFile is the store's, kept for the order.
func (s stepping) TellFile(tell func(error)) {
	s.unclosed.tell.Store(&tell)
	s.Writer.TellFile(tell)
}

// receives says that the write name has come, and is why it is not stored
// where the database's file is lost.
func (s stepping) receives(name string) error {
	s.at(received + name)
	u := s.unclosed
	if u.met != nil && u.met.CompareAndSwap(true, false) {
		u.lost.Store(true)
		(*u.tell.Load())(spec.ErrNotClosed)
	}
	if u.lost.Load() {
		return spec.ErrNotClosed
	}
	return nil
}

// Close never closes a file that is lost: it stays this process's.
func (s stepping) Close() error {
	if s.unclosed.lost.Load() {
		return spec.ErrNotClosed
	}
	return s.Writer.Close()
}

func (s stepping) PutDecision(ctx context.Context, d spec.Decision, events []spec.EventPut) error {
	if err := s.receives("PutDecision"); err != nil {
		return err
	}
	err := s.Writer.PutDecision(ctx, d, events)
	s.at(stored + "PutDecision")
	return err
}

func (s stepping) DenyDecision(ctx context.Context, d spec.Decision) error {
	if err := s.receives("DenyDecision"); err != nil {
		return err
	}
	err := s.Writer.DenyDecision(ctx, d)
	s.at(stored + "DenyDecision")
	return err
}

func (s stepping) CountSend(ctx context.Context, c spec.SendCount) (int, error) {
	if err := s.receives("CountSend"); err != nil {
		return 0, err
	}
	n, err := s.Writer.CountSend(ctx, c)
	s.at(stored + "CountSend")
	return n, err
}

func (s stepping) RecordLine(ctx context.Context, project string, line []byte) error {
	if bytes.Contains(line, []byte(ledger.WriteGranted)) {
		err := s.Writer.RecordLine(ctx, project, line)
		s.at(stepGranted)
		return err
	}
	return s.Writer.RecordLine(ctx, project, line)
}

func (s stepping) SealLine(ctx context.Context, project string, line []byte) ([]byte, error) {
	if err := s.receives("SealLine"); err != nil {
		return nil, err
	}
	as, err := s.Writer.SealLine(ctx, project, line)
	s.at(stored + "SealLine")
	return as, err
}

// steppingOpener opens the databases as stepping ones.
type steppingOpener struct {
	databases
	at       func(step string)
	unclosed *atomic.Bool // the order of that was met; nil, there is none
}

func (o steppingOpener) Open(ctx context.Context, name string) (io.Closer, error) {
	return o.stepped(o.databases.Open(ctx, name))
}

func (o steppingOpener) Make(ctx context.Context, name string) (io.Closer, error) {
	return o.stepped(o.databases.Make(ctx, name))
}

func (o steppingOpener) stepped(db io.Closer, err error) (io.Closer, error) {
	w, ok := db.(*store.Writer)
	if err != nil || !ok {
		return db, err
	}
	o.at(stepOpened)
	return stepping{Writer: w, at: o.at, unclosed: &unclosed{met: o.unclosed}}, nil
}

// standingAt is skein-database in the environment's home, which takes
// whoever holds the Engine's lock for the installed Engine. At step it
// prints it, and from then on the whole of it stands still, its health too.
func standingAt(ctx context.Context, step string) int {
	say := func(format string, a ...any) { _, _ = fmt.Fprintf(os.Stderr, format+"\n", a...) } //nolint:forbidigo // the child's own stderr
	d, err := dirs.ReadHere(os.Getenv)
	if err != nil {
		say("%v", err)
		return 1
	}
	sockets, err := dirs.Sockets(d)
	if err != nil {
		say("%v", err)
		return 1
	}
	var stands atomic.Bool
	at := func(s string) {
		if s == step && stands.CompareAndSwap(false, true) {
			fmt.Println(s) //nolint:forbidigo // its parent reads it
		}
		if stands.Load() {
			select {}
		}
	}
	err = process.Run(ctx, process.Config{State: d.State, Sockets: sockets, Start: ownStart(say), Build: "a build",
		Databases: steppingOpener{databases: databases{dirs: d, say: say}, at: at}, Machine: "box",
		Installed: func(context.Context, int) (bool, error) { return true, nil },
		Waiting:   func() (int, error) { at(""); return 0, nil }, // every answer passes here
		Step:      at, Say: say})
	if err != nil {
		say("%v", err)
		return 1
	}
	return 0
}

// asTheEngine takes the Engine's lock of state, which lets this process
// write, until the func it returns.
func asTheEngine(ctx context.Context, state string) (release func(), err error) {
	if err := os.MkdirAll(state, 0o700); err != nil {
		return nil, err
	}
	path := filepath.Join(state, spec.EngineLockName)
	l, err := lock.Wait(ctx, path, path+".note")
	if err != nil {
		return nil, err
	}
	if err := l.Note("the test's"); err != nil {
		return nil, errors.Join(err, l.Release())
	}
	return func() { _ = l.Release() }, nil // the test's end
}

func theDecision() spec.Decision {
	at := time.Date(2026, 12, 7, 6, 0, 0, 0, time.UTC)
	return spec.Decision{ID: theCall, Project: "acme", Machine: "box", Agent: "builder-2", Run: "a session",
		Rule: "rate", Hook: "PreToolUse", Outcome: spec.DecisionAllow, Asked: at, Decided: at}
}

// actions is how many lines of acme's history each action has, and how many
// name theCall.
func actions(t *testing.T, c *databaseclient.Client) (lines map[string]int, calls int) {
	t.Helper()
	var out bytes.Buffer
	if err := c.LedgerLines(t.Context(), "", &out); err != nil {
		t.Fatal(err)
	}
	lines = map[string]int{}
	for l := range bytes.Lines(out.Bytes()) {
		var line struct {
			Action string `json:"action"`
			Reason string `json:"reason"`
		}
		if err := json.Unmarshal(l, &line); err != nil {
			t.Fatalf("%s: %v", l, err)
		}
		lines[line.Action]++
		if strings.Contains(line.Reason, theCall) {
			calls++
		}
	}
	return lines, calls
}

// skein-database killed, or hung, at any step of its start or of a write is
// started again, and each write that waited is answered, as it would have
// been the first time, and is stored once. One that hangs between taking its
// lock and noting whose it is can't be ended, since nothing names it: the
// writes wait, their askers are told so, and they are stored once it is gone.
//
// What it costs when this fails: a crash loses a row the Engine was told is
// stored, or stores twice what was asked once: a send counted double is a
// message refused, and a history line is there twice for good.
func TestADatabaseEndedAtAnyStepOfAWriteLosesAndDoublesNothing(t *testing.T) {
	t.Parallel()
	for _, how := range []string{"killed", "hung"} {
		for _, step := range slices.Concat(process.Steps(), writeSteps()) {
			t.Run(how+"/"+step, func(t *testing.T) {
				t.Parallel()
				writesThrough(t, how == "killed", step)
			})
		}
	}
}

// writesThrough makes one write of each kind while the first skein-database
// that starts stands still at step, where killed is true killed there.
func writesThrough(t *testing.T, killed bool, step string) {
	t.Helper()
	h := newHome(t)
	release, err := asTheEngine(t.Context(), h.dirs.State)
	if err != nil {
		t.Fatal(err)
	}
	defer release()

	stood, first := make(chan struct{}), spec.EngineStarted{}
	var end func() // kills the first
	s := h.starter(t)
	s.HungAfter = time.Second
	s.Start = func() (spec.EngineStarted, error) {
		if first.Ended != nil {
			_, _, ran := h.start(t, []string{standsAt + "=" + "nowhere"})
			return ran, nil
		}
		c, out, ran := h.start(t, []string{standsAt + "=" + step})
		kill := func() { _ = c.Process.Kill() } // Ended is waited for below
		first, end = ran, kill
		go func() {
			if line, _ := out.ReadString('\n'); strings.TrimSpace(line) != step { // an end is a line that is not the step
				return
			}
			if killed {
				kill()
			}
			close(stood)
		}()
		return ran, nil
	}
	p := databaseclient.At(h.dirs.State)
	t.Cleanup(p.Close)
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	queue := func(name string) (*databaseclient.Queue, *databaseclient.Client) {
		q := databaseclient.NewQueue(func(ctx context.Context, m spec.DatabaseMessage) (spec.DatabaseAnswer, error) {
			return sent(ctx, s, p, name, m)
		}, 5)
		go q.Run(ctx)
		return q, databaseclient.New(q.Send, "a run")
	}
	fleets, c := queue(acme)
	machines, sends := queue(ofMachine)
	at := theDecision().Asked
	count := spec.SendCount{Project: "acme", Agent: "builder-2", To: "hub", At: at, Window: time.Hour, Limit: 10}
	if !killed && step == process.StepLocked {
		if err := c.PutDecision(t.Context(), theDecision(), nil); err == nil || !strings.Contains(err.Error(), "names no process to end") {
			t.Fatalf("with a lock that names nobody, the decision came to %v, want that nothing names who to end", err)
		}
		end()
		<-first.Ended
	}
	if err := c.PutDecision(t.Context(), theDecision(), nil); err != nil {
		t.Fatalf("the decision: %v", err)
	}
	if n, err := sends.CountSend(t.Context(), count); err != nil || n != 0 {
		t.Fatalf("the first send counts %d before it, %v, want none", n, err)
	}
	line, err := json.Marshal(ledger.Line{Machine: "box", At: at, Project: "acme", Action: ownAction, By: "test"}) //nolint:forbidigo // a line as its writer sends it
	if err != nil {
		t.Fatal(err)
	}
	if err := c.RecordLine(t.Context(), "acme", line); err != nil {
		t.Fatalf("the line: %v", err)
	}

	select {
	case <-stood:
	default:
		t.Fatalf("every write was answered, and it never stood at %q", step)
	}
	select {
	case <-first.Ended:
	case <-time.After(hang):
		t.Error("the one that stood there still runs")
	}
	count.At = at.Add(time.Minute)
	if n, err := sends.CountSend(t.Context(), count); err != nil || n != 1 {
		t.Errorf("the second send counts %d before it, %v, want the first, once", n, err)
	}
	if lines, calls := actions(t, c); calls != 1 || lines[ownAction] != 1 {
		t.Errorf("the history has the decision %d times and the line %d times, want each once: %v", calls, lines[ownAction], lines)
	}
	if aside := slices.Concat(fleets.SetAside(), machines.SetAside()); len(aside) != 0 {
		t.Errorf("writes were set aside: %+v", aside)
	}
}

// sent is one try of m, as the Engine makes it: where it is not answered,
// skein-database is brought up, and it is sent once more.
func sent(ctx context.Context, s databaseclient.Starter, p *databaseclient.Program, name string, m spec.DatabaseMessage) (spec.DatabaseAnswer, error) {
	try := func() (spec.DatabaseAnswer, error) {
		limited, done := context.WithTimeout(ctx, tryWait)
		defer done()
		return p.To(name)(limited, m)
	}
	a, err := try()
	if err == nil {
		return a, nil
	}
	up, down := s.Up(ctx)
	if down != nil {
		return a, errors.Join(err, down)
	}
	defer up.Close()
	limited, done := context.WithTimeout(ctx, tryWait)
	defer done()
	if err := up.Make(limited, name); err != nil {
		return a, err
	}
	return try()
}

// The steps of the Engine's own at which it stands still, beside those of
// the write it sent.
const (
	engineAsks    = "the call decided, nothing sent"
	engineHears   = "the answer come, the call not let through"
	engineAllowed = "the call let through"
)

// guard is an Engine that decides one call, stands still for good at step,
// once it has printed it, and lets no call through that is not confirmed.
func guard(ctx context.Context, state, step string) error {
	if _, err := asTheEngine(ctx, state); err != nil {
		return err
	}
	at := func(s string) {
		if s == step {
			fmt.Println(s) //nolint:forbidigo // its parent reads it
			select {}
		}
	}
	p := databaseclient.At(state)
	q := databaseclient.NewQueue(func(ctx context.Context, m spec.DatabaseMessage) (spec.DatabaseAnswer, error) {
		if err := p.Make(ctx, acme); err != nil {
			return spec.DatabaseAnswer{}, err
		}
		at(engineAsks)
		a, err := p.To(acme)(ctx, m)
		if a.Refused == nil { // the first try is, to be told the copy it writes to
			at(engineHears)
		}
		return a, err
	}, 1)
	go q.Run(ctx)
	if err := databaseclient.New(q.Send, "the first Engine's").PutDecision(ctx, theDecision(), nil); err != nil {
		return err
	}
	at(engineAllowed)
	select {}
}

// An Engine that hangs, and is then killed, at any step of a guarded call
// has let none through whose decision is not stored, and the same call asked
// of the next Engine is stored once. While the first one hangs, no other
// process writes.
//
// What it costs when this fails: an agent ran a command that skein's history
// does not have, or two Engines write one fleet's rows.
func TestAnEngineEndedAtAnyStepOfAGuardedCallLeavesNoneUnrecorded(t *testing.T) {
	t.Parallel()
	for step, want := range map[string]int{ // how often the decision is stored once it is killed
		engineAsks:               0,
		received + "PutDecision": -1, // the write goes on, or ends with its asker
		stored + "PutDecision":   1,
		engineHears:              1,
		engineAllowed:            1,
	} {
		t.Run(step, func(t *testing.T) {
			t.Parallel()
			reached, dead := make(chan struct{}), make(chan struct{})
			var once atomic.Bool
			h, p := served(t, func(d databases) process.Opener {
				return steppingOpener{databases: d, at: func(s string) {
					if s == step && once.CompareAndSwap(false, true) {
						close(reached)
						<-dead
					}
				}}
			})
			c := exec.Command(itself(t), asGuard, h.dirs.State, step) //nolint:gosec,noctx // this test binary, killed below
			c.Env = testkit.Clean(os.Environ())
			out, err := c.StdoutPipe()
			if err != nil {
				t.Fatal(err)
			}
			if err := c.Start(); err != nil {
				t.Fatal(err)
			}
			said := make(chan string, 1)
			go func() {
				line, _ := bufio.NewReader(out).ReadString('\n') // an end is a line that is not the step
				said <- strings.TrimSpace(line)
			}()
			var fault string
			select {
			case <-reached:
			case line := <-said:
				if line != step {
					fault = fmt.Sprintf("the Engine said %q, want it standing at %q", line, step)
				}
			case <-time.After(hang):
				fault = "the Engine never came to the step"
			}
			direct := databaseclient.New(p.To(acme), "another's")
			if err := direct.PutDecision(t.Context(), theDecision(), nil); fault == "" && (err == nil || !strings.Contains(err.Error(), spec.ErrNotWriter.Error())) {
				fault = fmt.Sprintf("while the Engine hangs, another process's write came to %v, want it refused", err)
			}
			_ = c.Process.Kill() // it may have ended
			_ = c.Wait()         // killed
			close(dead)
			if fault != "" {
				t.Fatal(fault)
			}

			release, err := asTheEngine(t.Context(), h.dirs.State)
			if err != nil {
				t.Fatal(err)
			}
			defer release()
			if err := p.Make(t.Context(), acme); err != nil {
				t.Fatal(err)
			}
			if _, calls := actions(t, direct); want >= 0 && calls != want {
				t.Errorf("the killed Engine left the decision stored %d times, want %d", calls, want)
			}
			q := databaseclient.NewQueue(p.To(acme), 1)
			ctx, stop := context.WithCancel(t.Context())
			defer stop()
			go q.Run(ctx)
			next := databaseclient.New(q.Send, "the next Engine's")
			if err := next.PutDecision(t.Context(), theDecision(), nil); err != nil {
				t.Fatal(err)
			}
			if _, calls := actions(t, next); calls != 1 {
				t.Errorf("asked again of the next Engine, the decision is stored %d times, want once", calls)
			}
		})
	}
}
