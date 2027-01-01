package process

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/engine/host/door"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// decided is a fleet's database that keeps the decisions put into it, or
// refuses them with err.
type decided struct {
	fleetDB
	rows    []spec.Decision
	events  []string // put on their own
	with    []string // put with a decision
	err     error
	refuses bool   // a decision that brings events
	slow    func() // runs as a row is written
}

func (d *decided) PutEvent(_ context.Context, e spec.SpoolEvent, _ []byte) error {
	d.events = append(d.events, e.ID)
	return nil
}

func (d *decided) PutDecision(_ context.Context, row spec.Decision, events []spec.EventPut) error {
	if d.slow != nil {
		d.slow()
	}
	if d.err != nil {
		return d.err
	}
	if d.refuses && len(events) > 0 {
		return spec.ErrRefusedRow
	}
	for _, p := range events {
		d.with = append(d.with, p.Event.ID)
	}
	d.rows = append(d.rows, row)
	return nil
}

func (d *decided) DenyDecision(_ context.Context, deny spec.Decision) error {
	for i := range d.rows {
		if d.rows[i].ID == deny.ID && d.rows[i].Outcome == spec.DecisionAllow {
			d.rows[i].Outcome = spec.DecisionDeny
		}
	}
	return nil
}

// An answer ready too late for its hook is not given and its row does not
// say allow, whether it was the deciding that took long or the writing, or
// the hook hung up as the row was written.
//
// What it costs when this fails: the record says skein let through a call
// that was refused.
func TestAnAnswerTooLateForItsHookIsNeverRecordedAsAllow(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		left                 time.Duration // before the hook gives up
		decides, writes, hup bool          // what takes the time, or ends the wait
	}{
		"the deciding is late":                {left: inTime + 50*time.Millisecond, decides: true},
		"the writing is late":                 {left: inTime + 50*time.Millisecond, writes: true},
		"the hook hangs up as the row is put": {left: time.Hour, hup: true},
		"no time is left when it arrives":     {left: time.Second},
	} {
		ctx, hangUp := context.WithCancel(t.Context())
		by := time.Now().Add(c.left)
		var until context.Context // the deciding's own, which ends at the cutoff
		db := &decided{o: &opened{}, name: "acme"}
		switch {
		case c.writes:
			db.slow = func() { <-until.Done() }
		case c.hup:
			db.slow = hangUp
		}
		fl := NewFleets(time.Now)
		fl.open = func(string) (FleetDatabase, error) { return db, nil }
		fl.decide = func(ctx context.Context, _ spec.HookAsk, _ spec.Fleet, _ PutEvent, _ spec.BindingRows) (spec.HookAnswer, error) {
			until = ctx
			if c.decides {
				<-ctx.Done()
			}
			return spec.HookAnswer{Contract: spec.DoorVersion, Decision: spec.HookAllow}, nil
		}
		file := filepath.Join(isolate.TempDir(t), "skein.toml")
		if err := os.WriteFile(file, []byte("[project]\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := fl.Own(spec.Fleet{Name: "acme", File: file}); err != nil {
			t.Fatal(err)
		}
		_, err := fl.Decide(ctx, spec.HookAsk{ID: "q1", Event: "PreToolUse", Guard: "gate", Caller: spec.HookCaller{Project: "acme"}, By: by})
		if !errors.Is(err, errTooLate) {
			t.Errorf("%s: %v, want no answer", name, err)
		}
		if len(db.rows) != 1 || db.rows[0].Outcome != spec.DecisionDeny {
			t.Errorf("%s: rows %+v, want one deny", name, db.rows)
		}
		hangUp()
	}
}

// A guard's question of an owned fleet is answered over the socket's own
// handler, its row written before the answer leaves. Where the row can't be
// written no answer is given, and a fleet with no database that this machine
// never set up is refused, naming the command that does. An
// event that is no guard's question is answered with no decision's row, however
// near the hook is to giving up. None of those writes a row.
//
// What it costs when this fails: a call is let through with nothing to show
// who let it, or the engine answers for a fleet it does not keep.
func TestAGuardsQuestionIsAnsweredOnceItsRowIsWritten(t *testing.T) {
	t.Parallel()
	asked := time.Date(2026, 12, 7, 6, 0, 0, 0, time.UTC)
	now := asked.Add(time.Second)
	db := &decided{o: &opened{}, name: "acme"}
	fl := NewFleets(func() time.Time { return now })
	fl.open = func(string) (FleetDatabase, error) { return db, nil }
	fl.has = func(string) (bool, error) { return false, nil }
	var answers spec.HookDecision
	fl.host = "box"
	fl.decide = func(ctx context.Context, ask spec.HookAsk, fleet spec.Fleet, put PutEvent, _ spec.BindingRows) (spec.HookAnswer, error) {
		if fleet.Name != "acme" || fleet.Env["HELD"] != "1" {
			t.Errorf("decided for %+v, want acme with the environment it was listed with", fleet)
		}
		if err := put(ctx, spec.SpoolEvent{ID: ask.ID + ".stop.1"}, nil); err != nil {
			return spec.HookAnswer{}, err
		}
		return spec.HookAnswer{Contract: spec.DoorVersion, Decision: answers, Exit: 2}, nil
	}
	file := filepath.Join(isolate.TempDir(t), "skein.toml")
	if err := os.WriteFile(file, []byte("[project]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := fl.own(spec.Fleet{Name: "acme", File: file, Env: map[string]string{"HELD": "1"}}, true); err != nil {
		t.Fatal(err)
	}
	h := door.Handler(fl)
	ask := func(change func(*spec.HookAsk)) (int, spec.HookAnswer) {
		t.Helper()
		q := spec.HookAsk{Contract: spec.DoorVersion, ID: "q1", Runtime: "claude", Event: "PreToolUse", Guard: "gate",
			Caller: spec.HookCaller{Project: "acme", Agent: "hub", Run: "r1"}, Payload: []byte(strings.Repeat("x", 100<<10)), Started: asked}
		change(&q)
		b, err := json.Marshal(q)
		if err != nil {
			t.Fatal(err)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), http.MethodPost, spec.HookAskPath, strings.NewReader(string(b))))
		var a spec.HookAnswer
		if w.Code == http.StatusOK {
			if err := json.Unmarshal(w.Body.Bytes(), &a); err != nil {
				t.Fatal(err)
			}
		}
		return w.Code, a
	}

	for i, c := range []struct {
		said    spec.HookDecision
		outcome string
	}{{spec.HookAllow, spec.DecisionAllow}, {spec.HookRefuse, spec.DecisionDeny}, {spec.HookPrompt, spec.DecisionUnread}} {
		answers = c.said
		code, a := ask(func(*spec.HookAsk) {})
		want := spec.Decision{ID: "q1", Project: "acme", Machine: "box", Agent: "hub", Run: "r1", Rule: "gate", Hook: "PreToolUse",
			Outcome: c.outcome, Asked: asked, Decided: now}
		if code != http.StatusOK || a.Decision != c.said || a.Exit != 2 {
			t.Fatalf("%s: %d %+v", c.said, code, a)
		}
		if len(db.rows) != i+1 || !db.rows[i].Asked.Equal(want.Asked) {
			t.Fatalf("%s: rows %+v", c.said, db.rows)
		}
		got := db.rows[i]
		got.Asked = want.Asked
		if got != want {
			t.Errorf("%s: the row is %+v, want %+v", c.said, got, want)
		}
	}

	if want := []string{"q1.stop.1", "q1.stop.1", "q1.stop.1"}; !slices.Equal(db.events, want) {
		t.Errorf("the fleet's database holds the events %q, want %q", db.events, want)
	}
	kept := len(db.rows)
	for _, c := range []struct {
		what   string
		change func(*spec.HookAsk)
		status int
	}{
		{"an event with no guard", func(q *spec.HookAsk) { q.Guard, q.By = "", time.Now().Add(time.Second) }, http.StatusOK},
		{"a fleet never set up", func(q *spec.HookAsk) { q.Caller.Project = "tidy" }, http.StatusInternalServerError},
		{"a question with no id", func(q *spec.HookAsk) { q.ID = "" }, http.StatusBadRequest},
		{"another contract", func(q *spec.HookAsk) { q.Contract++ }, http.StatusConflict},
	} {
		if code, _ := ask(c.change); code != c.status {
			t.Errorf("%s: %d, want %d", c.what, code, c.status)
		}
	}
	db.err = errors.New("the disk is full")
	if code, _ := ask(func(*spec.HookAsk) {}); code != http.StatusInternalServerError {
		t.Errorf("a row that can't be written: %d, want no answer", code)
	}
	if len(db.rows) != kept {
		t.Errorf("rows written by the questions left unanswered: %+v", db.rows[kept:])
	}
}

// A fleet that was not handed over is answered all the same: from the database
// it has, or one made for a fleet this machine has set up. With neither the
// refusal names the command that sets it up, and no database is made.
//
// What it costs when this fails: after `skein fleet stop`, or an upgrade, every tool
// call of every running session is refused.
func TestAFleetNotHandedOverIsAnsweredByName(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct{ has, registered, answered bool }{
		"has a database":     {has: true, answered: true},
		"set up, none yet":   {registered: true, answered: true},
		"neither of the two": {},
	} {
		made := 0
		fl := NewFleets(time.Now)
		fl.open = func(string) (FleetDatabase, error) { made++; return &decided{o: &opened{}, name: "acme"}, nil }
		fl.has = func(string) (bool, error) { return c.has, nil }
		fl.registered = func(string) (bool, error) { return c.registered, nil }
		fl.decide = func(context.Context, spec.HookAsk, spec.Fleet, PutEvent, spec.BindingRows) (spec.HookAnswer, error) {
			return spec.HookAnswer{Contract: spec.DoorVersion, Decision: spec.HookAllow}, nil
		}
		_, err := fl.Decide(t.Context(), spec.HookAsk{ID: "q1", Event: "PreToolUse", Guard: "gate", Caller: spec.HookCaller{Project: "acme"}})
		switch {
		case c.answered && (err != nil || made != 1):
			t.Errorf("%s: %v with %d databases opened, want an answer from one", name, err, made)
		case !c.answered && (err == nil || !strings.Contains(err.Error(), "skein fleet init") || made != 0):
			t.Errorf("%s: %v with %d databases opened, want a refusal naming setup and none", name, err, made)
		}
	}
}

// A hook's question that finds no binding for its agent takes in what its
// fleet's hooks kept unsent, a session's start among them, into the fleet's
// database and reads again, so the answer reads the binding that start made;
// the answer is given though the take-in fails, which its own loop says.
//
// What it costs when this fails: a session's first prompt, which comes
// before the take-in's loop next runs, finds its agent bound to no session
// of its own and is counted as no step.
func TestAHooksQuestionTakesInItsFleetsUnsentEventsWhereItsBindingIsUnread(t *testing.T) {
	t.Parallel()
	db := &bound{decided: acmeDB(), held: map[string]spec.Binding{}, easy: true}
	fl := NewFleets(time.Now)
	fl.open = func(string) (FleetDatabase, error) { return db, nil }
	fl.has = func(string) (bool, error) { return true, nil }
	var tookMu sync.Mutex // the background take-in after the answer also calls takeFleet
	var took []string
	fl.takeFleet = func(fleet string, put func(spec.SpoolEvent, []byte) error) error {
		tookMu.Lock()
		took = append(took, fleet)
		tookMu.Unlock()
		if err := put(spec.SpoolEvent{ID: "start-1", Project: fleet}, nil); err != nil {
			return err
		}
		return errors.New("a second file could not be read")
	}
	fl.decide = func(ctx context.Context, _ spec.HookAsk, _ spec.Fleet, _ PutEvent, binds spec.BindingRows) (spec.HookAnswer, error) {
		_, _ = binds.Binding(ctx, "acme", "hub")
		db.mu.Lock()
		seen := slices.Clone(db.events)
		db.mu.Unlock()
		if !slices.Equal(seen, []string{"start-1"}) {
			t.Errorf("the binding was read with %v taken in, want the start first", seen)
		}
		return spec.HookAnswer{Contract: spec.DoorVersion}, nil
	}
	ask := spec.HookAsk{Contract: spec.DoorVersion, ID: "q1", Runtime: "claude", Event: "UserPromptSubmit", Caller: spec.HookCaller{Project: "acme", Agent: "hub"}}
	_, err := fl.Decide(t.Context(), ask)
	fl.settle(t)
	tookMu.Lock()
	defer tookMu.Unlock()
	if err != nil || !slices.Equal(slices.Compact(took), []string{"acme"}) {
		t.Errorf("Decide: %v, took in %v, want an answer after acme's events", err, took)
	}
}

// A question to be answered alone opens no database and writes no row: the
// database is what a slow Engine may be waiting on.
//
// What it costs when this fails: the answer given for a slow Engine waits on
// the very thing that made it slow, and the call is refused.
func TestAQuestionAskedAloneTouchesNoDatabase(t *testing.T) {
	t.Parallel()
	fl := NewFleets(time.Now)
	fl.open = func(string) (FleetDatabase, error) {
		t.Error("a database was opened")
		return nil, errors.New("not opened")
	}
	fl.decide = func(_ context.Context, ask spec.HookAsk, _ spec.Fleet, _ PutEvent, binds spec.BindingRows) (spec.HookAnswer, error) {
		if ask.AloneAfter != time.Second || binds != nil {
			t.Errorf("decided with %v, %v", ask.AloneAfter, binds)
		}
		return spec.HookAnswer{Contract: spec.DoorVersion, Decision: spec.HookAllow}, nil
	}
	a, err := fl.Decide(t.Context(), spec.HookAsk{ID: "q1", Event: "PreToolUse", Caller: spec.HookCaller{Project: "acme"}, AloneAfter: time.Second})
	if err != nil || a.Decision != spec.HookAllow {
		t.Errorf("it answered %+v, %v", a, err)
	}
}

// The engine says a tool call is waiting from a hook's question's arrival to
// its answer, and no longer.
//
// What it costs when this fails: a database holds everything for its
// compaction's end while a tool call waits on the engine.
func TestTheEngineSaysWhetherAToolCallWaits(t *testing.T) {
	t.Parallel()
	fl := NewFleets(time.Now)
	fl.open = func(string) (FleetDatabase, error) { return &decided{o: &opened{}, name: "acme"}, nil }
	h := door.Handler(fl)
	waiting := func() bool {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), http.MethodGet, spec.EngineToolWaitingPath, nil))
		var a spec.EngineToolWaiting
		if err := json.Unmarshal(w.Body.Bytes(), &a); err != nil || w.Code != http.StatusOK || a.Contract != spec.DoorVersion {
			t.Fatalf("%d %s (%v)", w.Code, w.Body, err)
		}
		return a.Waiting
	}
	var during bool
	fl.decide = func(context.Context, spec.HookAsk, spec.Fleet, PutEvent, spec.BindingRows) (spec.HookAnswer, error) {
		during = waiting()
		return spec.HookAnswer{}, errors.New("no answer")
	}
	if waiting() {
		t.Error("a tool call waits before any was asked about")
	}
	// answered alone, so the question reads no row; its end is an error's
	if _, err := fl.Decide(t.Context(), spec.HookAsk{ID: "q1", Event: "PreToolUse", AloneAfter: time.Second}); err == nil {
		t.Fatal("the question was answered")
	}
	if !during || waiting() {
		t.Errorf("waiting while asked %v, after %v; want true, false", during, waiting())
	}
}
