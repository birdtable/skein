package door

import (
	"bytes"
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// commandDoor is the door's handler over a keeper that owns acme, served
// for the test, its clock the test's to move.
func commandDoor(t *testing.T, now *time.Time) *httptest.Server {
	t.Helper()
	k := &keeper{owned: []spec.EngineFleet{{Name: "acme", File: "/box/acme/skein.toml"}}}
	mux := http.NewServeMux()
	commandRoutes(mux, k, newCommands(func() time.Time { return *now }))
	s := httptest.NewServer(mux)
	t.Cleanup(s.Close)
	return s
}

// served sends method path with body v, and decodes a 200's or a 202's
// answer into out; it answers the status.
func served(t *testing.T, s *httptest.Server, method, path string, v, out any) int {
	t.Helper()
	var body bytes.Buffer
	if v != nil {
		if err := json.NewEncoder(&body).Encode(v); err != nil {
			t.Fatal(err)
		}
	}
	req, err := http.NewRequestWithContext(t.Context(), method, s.URL+path, &body)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := s.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if out != nil && (resp.StatusCode == http.StatusOK || resp.StatusCode == http.StatusAccepted) {
		if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
			t.Fatal(err)
		}
	}
	return resp.StatusCode
}

// startCmd is a person's start of hub in acme, its plan's digest d.
func startCmd(d string) spec.EngineCommand {
	return spec.EngineCommand{Contract: spec.DoorVersion, Fleet: "acme", File: "/box/acme/skein.toml", Command: "start", Args: map[string]string{"agent": "hub"}, Plan: d}
}

// A Command is held only for a fleet the engine owns whose worker asks:
// the machine, a fleet not owned, one owned from another roster file, and
// a fleet no worker asked for within
// workerGone are refused as no worker, and a Command with no plan is not
// one.
//
// What it costs when this fails: a command hands its Command to a fleet
// nothing applies, and waits, where it should have run its own round.
func TestACommandNeedsAWorkerThatAsks(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 7, 9, 0, 0, 0, time.UTC)
	s := commandDoor(t, &now)
	for name, c := range map[string]spec.EngineCommand{
		"the machine":    {Contract: spec.DoorVersion, Command: "stop", Plan: "d"},
		"not owned":      {Contract: spec.DoorVersion, Fleet: "tidy", Command: "start", Plan: "d"},
		"no worker yet":  startCmd("d"),
		"another engine": {Contract: 9, Fleet: "acme", Command: "start", Plan: "d"},
	} {
		if got := served(t, s, http.MethodPost, ApplyPath, c, nil); got != http.StatusConflict {
			t.Errorf("%s: %d, want 409", name, got)
		}
	}
	if got := served(t, s, http.MethodGet, PendingPath+"?fleet=acme", nil, nil); got != http.StatusNoContent {
		t.Fatalf("a worker's ask with none waiting: %d, want 204", got)
	}
	if got := served(t, s, http.MethodPost, ApplyPath, startCmd(""), nil); got != http.StatusBadRequest {
		t.Errorf("a Command with no plan: %d, want 400", got)
	}
	other := startCmd("d")
	other.File = "/box/other/skein.toml"
	if got := served(t, s, http.MethodPost, ApplyPath, other, nil); got != http.StatusConflict {
		t.Errorf("a Command planned from another roster: %d, want 409", got)
	}
	var q spec.EngineQueued
	if got := served(t, s, http.MethodPost, ApplyPath, startCmd("d"), &q); got != http.StatusOK || q.ID == "" {
		t.Errorf("a Command after the worker asked: %d %+v, want it taken", got, q)
	}
	now = now.Add(workerGone + time.Second)
	if got := served(t, s, http.MethodPost, ApplyPath, startCmd("d"), nil); got != http.StatusConflict {
		t.Errorf("a Command %s after the worker's last ask: %d, want 409", workerGone, got)
	}
}

// A Command goes to the worker that waits for its fleet, whole, with its
// caller and the engine's id; the caller waits for what was done, not done
// until the worker says, then the worker's answer as it gave it, once.
//
// What it costs when this fails: an agent's Command applied as a person's,
// a caller told of another Command's outcome, or one answered twice.
func TestACommandIsHandedOnAndAnswered(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 7, 9, 0, 0, 0, time.UTC)
	s := commandDoor(t, &now)
	served(t, s, http.MethodGet, PendingPath+"?fleet=acme", nil, nil) // the worker has asked
	taken := make(chan spec.EngineCommand, 1)
	go func() {
		var c spec.EngineCommand
		served(t, s, http.MethodGet, PendingPath+"?fleet=acme&wait=10s", nil, &c)
		taken <- c
	}()
	sent := startCmd("d")
	sent.Caller = "hub"
	var q spec.EngineQueued
	if code := served(t, s, http.MethodPost, ApplyPath, sent, &q); code != http.StatusOK {
		t.Fatalf("the Command: %d", code)
	}
	got := <-taken
	if got.ID != q.ID || got.Caller != "hub" || got.Args["agent"] != "hub" || got.Plan != "d" {
		t.Fatalf("the worker took %+v, want the Command sent, id %s", got, q.ID)
	}
	if code := served(t, s, http.MethodGet, AppliedPath+"/"+q.ID, nil, nil); code != http.StatusAccepted {
		t.Errorf("a Command not done yet: %d, want 202", code)
	}
	done := spec.EngineApplied{Contract: spec.DoorVersion, ID: q.ID, Code: 5,
		Actions: []spec.EngineAction{{Action: "start hub", Outcome: spec.EngineActionRefused, Reason: "the cap"}}}
	if code := served(t, s, http.MethodPost, AppliedPath, done, nil); code != http.StatusOK {
		t.Fatalf("the worker's answer: %d", code)
	}
	if code := served(t, s, http.MethodPost, AppliedPath, done, nil); code != http.StatusConflict {
		t.Errorf("a second answer: %d, want 409", code)
	}
	var a spec.EngineApplied
	if code := served(t, s, http.MethodGet, AppliedPath+"/"+q.ID+"?wait=1s", nil, &a); code != http.StatusOK || a.Code != 5 || len(a.Actions) != 1 || a.Actions[0].Reason != "the cap" {
		t.Errorf("what was done: %d %+v", code, a)
	}
	if code := served(t, s, http.MethodGet, AppliedPath+"/nope", nil, nil); code != http.StatusNotFound {
		t.Errorf("what was done with no Command: %d, want 404", code)
	}
	if code := served(t, s, http.MethodPost, AppliedPath, spec.EngineApplied{Contract: spec.DoorVersion, ID: "nope"}, nil); code != http.StatusNotFound {
		t.Errorf("an answer for no Command: %d, want 404", code)
	}
}

// A Command no worker took within the command's own bound is never handed
// to one: a worker that asks later is given nothing, and the caller reads
// that nothing was applied, with not ready's code; one taken inside the
// bound is the worker's.
//
// What it costs when this fails: a worker that comes back late applies a
// stop the person was told was not done.
func TestACommandNoWorkerTookInTimeIsNeverApplied(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 7, 9, 0, 0, 0, time.UTC)
	s := commandDoor(t, &now)
	served(t, s, http.MethodGet, PendingPath+"?fleet=acme", nil, nil) // the worker has asked
	var late, inTime spec.EngineQueued
	served(t, s, http.MethodPost, ApplyPath, startCmd("late"), &late)
	now = now.Add(2 * time.Second)
	served(t, s, http.MethodPost, ApplyPath, startCmd("in time"), &inTime)
	now = now.Add(spec.EngineCommandBound - time.Second) // past the late one's bound, inside the other's
	var got spec.EngineCommand
	if code := served(t, s, http.MethodGet, PendingPath+"?fleet=acme", nil, &got); code != http.StatusOK || got.ID != inTime.ID {
		t.Fatalf("the worker's ask: %d %+v, want only the Command inside the bound, %s", code, got, inTime.ID)
	}
	if code := served(t, s, http.MethodGet, PendingPath+"?fleet=acme", nil, nil); code != http.StatusNoContent {
		t.Fatalf("the worker's next ask: %d, want nothing, the late Command let go", code)
	}
	var a spec.EngineApplied
	if code := served(t, s, http.MethodGet, AppliedPath+"/"+late.ID, nil, &a); code != http.StatusOK || a.Code != 4 ||
		len(a.Actions) != 1 || a.Actions[0].Outcome != spec.EngineActionNotTaken {
		t.Errorf("the late Command's caller read %d %+v, want not taken, code 4", code, a)
	}
	if code := served(t, s, http.MethodPost, AppliedPath, spec.EngineApplied{Contract: spec.DoorVersion, ID: late.ID}, nil); code != http.StatusConflict {
		t.Errorf("a worker's answer for the late Command: %d, want 409", code)
	}
	var unasked spec.EngineQueued
	served(t, s, http.MethodPost, ApplyPath, startCmd("unasked"), &unasked)
	now = now.Add(spec.EngineCommandBound)
	var b spec.EngineApplied
	if code := served(t, s, http.MethodGet, AppliedPath+"/"+unasked.ID, nil, &b); code != http.StatusOK || b.Code != 4 {
		t.Errorf("a caller reading before any worker asks again: %d %+v, want not taken, code 4", code, b)
	}
}

// A Command for a fleet the engine does not own, with the roster it was
// planned from, gives that fleet a worker, started in the caller's
// environment, and is held in the fleet's one queue for it, with that
// environment and that roster, which the worker runs it in: a second one
// from another shell is held beside it, not refused. The Command is taken
// before that worker has asked. A fleet that can't be given a worker is
// refused as no worker, saying why.
//
// What it costs when this fails: on a fleet never handed to the Engine,
// every start, run and park is refused, or a send is, for the shell another
// one came from.
func TestAFleetNotOwnedIsGivenAWorkerForItsCommands(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 7, 9, 0, 0, 0, time.UTC)
	k := &keeper{owned: []spec.EngineFleet{{Name: "acme", File: "/box/acme/skein.toml"}}}
	mux := http.NewServeMux()
	c := newCommands(func() time.Time { return now })
	commandRoutes(mux, k, c)
	s := httptest.NewServer(mux)
	t.Cleanup(s.Close)

	for _, env := range []map[string]string{{"PATH": "/opt/tidy/bin:/usr/bin", "SKEIN_TMUX": "/opt/tmux"}, {"PATH": "/usr/bin"}} {
		tidy := spec.EngineCommand{Contract: spec.DoorVersion, Fleet: "tidy", File: "/box/tidy/skein.toml", Command: "start", Args: map[string]string{"agent": "hub"}, Plan: "d", Env: env}
		var q spec.EngineQueued
		if got := served(t, s, http.MethodPost, ApplyPath, tidy, &q); got != http.StatusOK || q.ID == "" {
			t.Fatalf("a Command for tidy, not owned: %d %+v, want it taken", got, q)
		}
		if last := k.reached[len(k.reached)-1]; !last.Same(spec.Fleet{Name: "tidy", File: "/box/tidy/skein.toml", Env: env}) {
			t.Errorf("given a worker: %+v, want tidy's, in its caller's environment", last)
		}
		var got spec.EngineCommand
		if code := served(t, s, http.MethodGet, PendingPath+"?fleet=tidy&kept=false", nil, &got); code != http.StatusOK || got.ID != q.ID || got.File != tidy.File || !maps.Equal(got.Env, env) {
			t.Errorf("tidy's worker asked: %d %+v, want the Command %s with its caller's roster and environment", code, got, q.ID)
		}
	}

	served(t, s, http.MethodGet, PendingPath+"?fleet=acme&kept=true", nil, nil) // acme's worker has asked
	own := startCmd("d")
	own.Env = map[string]string{"PATH": "/usr/bin"}
	served(t, s, http.MethodPost, ApplyPath, own, nil)
	var got spec.EngineCommand
	if code := served(t, s, http.MethodGet, PendingPath+"?fleet=acme&kept=true", nil, &got); code != http.StatusOK || got.Env != nil {
		t.Errorf("an owned fleet's worker asked: %d %+v, want its Command with no environment but the worker's own", code, got)
	}

	k.fail = errors.New("the roster file can't be read")
	if _, err := c.take(spec.EngineCommand{Fleet: "tidy", File: "/box/tidy/skein.toml"}, k); !errors.Is(err, spec.ErrEngineNoWorker) || !strings.Contains(err.Error(), "can't give it a worker: the roster file can't be read") {
		t.Errorf("a fleet that can't be given a worker: %v, want no worker, saying why", err)
	}
}

// A worker that waits for a Command is told at once when its fleet is owned
// and when it is let go, ahead of any Command that waits, and once: asking
// with the new word it waits again. A worker that was busy as it moved is
// told at its next ask, and one that asks with no word is told nothing.
//
// What it costs when this fails: up --apply --watch hands a fleet to an
// Engine whose worker never makes a round, or a fleet taken back is still
// reconciled.
func TestAWorkerIsToldWhenItsFleetIsKeptAndWhenNot(t *testing.T) {
	t.Parallel()
	k := &lockedKeeper{}
	mux := http.NewServeMux()
	c := newCommands(time.Now)
	commandRoutes(mux, k, c)
	s := httptest.NewServer(mux)
	t.Cleanup(s.Close)
	d := &Door{c: c}

	type told struct {
		code int
		cmd  spec.EngineCommand
	}
	ask := func(kept string) <-chan told {
		got := make(chan told, 1)
		go func() {
			var a told
			a.code = served(t, s, http.MethodGet, PendingPath+"?fleet=tidy&wait=30s"+kept, nil, &a.cmd)
			got <- a
		}()
		return got
	}
	waits := func() {
		t.Helper()
		for end := time.Now().Add(10 * time.Second); ; time.Sleep(time.Millisecond) { //nolint:forbidigo // looks again for the ask to be waiting
			c.mu.Lock()
			n, ch := c.asking["tidy"], c.wake["tidy"]
			c.mu.Unlock()
			if n == 1 && ch != nil {
				return
			}
			if time.Now().After(end) {
				t.Fatal("the worker's ask never waited")
			}
		}
	}
	for _, step := range []struct {
		took, says string
		kept       bool
	}{{"&kept=false", spec.EngineSaysKept, true}, {"&kept=true", spec.EngineSaysNotKept, false}} {
		got := ask(step.took)
		waits()
		k.set(step.kept)
		d.Kept("tidy")
		if a := <-got; a.code != http.StatusOK || a.cmd.ID != "" || a.cmd.Command != step.says {
			t.Fatalf("a waiting worker as its fleet moved: %+v, want it told %q", a, step.says)
		}
		if a := <-ask(step.took); a.cmd.Command != step.says {
			t.Errorf("a worker that asks after its fleet moved: %+v, want it told %q", a, step.says)
		}
	}
	if code := served(t, s, http.MethodGet, PendingPath+"?fleet=tidy&kept=false", nil, nil); code != http.StatusNoContent {
		t.Errorf("a worker that knows its fleet is not kept: %d, want nothing told", code)
	}
	if code := served(t, s, http.MethodGet, PendingPath+"?fleet=tidy", nil, nil); code != http.StatusNoContent {
		t.Errorf("an ask with no word on it: %d, want nothing told", code)
	}
}

// lockedKeeper is a keeper that owns tidy or nothing, as set says, read and
// set from two goroutines.
type lockedKeeper struct {
	keeper
	mu   sync.Mutex
	kept bool
}

func (k *lockedKeeper) set(kept bool) {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.kept = kept
}

func (k *lockedKeeper) Owned() []spec.EngineFleet {
	k.mu.Lock()
	defer k.mu.Unlock()
	if !k.kept {
		return nil
	}
	return []spec.EngineFleet{{Name: "tidy", File: "/box/tidy/skein.toml"}}
}
