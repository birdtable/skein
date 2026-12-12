package door

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"runtime"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// The tests here hold the invariants of a fleet's hand-over from its worker
// on call to its owned worker: every Command gets an answer, no two
// workers apply for one fleet at once (internal/engine/host/worker holds
// that one), and the first Command after a hand-over is answered at once.
// Each waits on a channel and a bound of a few seconds, never on a sleep to
// let a race happen; a request that should wait 50 s and is answered at once
// is told apart from one that waits by that bound.

// handoverBound is how long a request the door must answer at once may take
// in a test: far above a loaded machine's answer, far below the 50 s wait it
// would run to.
const handoverBound = 3 * time.Second

// handKeeper is a keeper whose owned list is safe to change while the door
// reads it: Own is what the Own route does, and OnCall puts any fleet on
// call.
type handKeeper struct {
	keeper
	mu sync.Mutex
}

func (h *handKeeper) Owned() []spec.EngineFleet {
	h.mu.Lock()
	defer h.mu.Unlock()
	return slices.Clone(h.owned)
}

func (h *handKeeper) OnCall(string, string, map[string]string) error { return nil }

func (h *handKeeper) Own(f spec.Fleet) ([]spec.EngineFleet, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.owned = append(h.owned, spec.EngineFleet{Name: f.Name, File: f.File, Since: time.Date(2026, 12, 7, 1, 0, 0, 0, time.UTC)})
	return slices.Clone(h.owned), nil
}

const acmeFile = "/box/acme/skein.toml"

// handover is a door over a keeper that owns nothing, with its commands, and
// the clock the test moves.
type handover struct {
	t   *testing.T
	s   *httptest.Server
	k   *handKeeper
	c   *commands
	now *time.Time
}

func newHandover(t *testing.T, full bool) *handover {
	t.Helper()
	now := time.Date(2026, 12, 12, 23, 0, 0, 0, time.UTC)
	h := &handover{t: t, k: &handKeeper{}, now: &now}
	if full { // the real routes, Own and Let go among them
		h.s = httptest.NewServer(handler(h.k, nil))
	} else {
		h.c = newCommands(func() time.Time { return *h.now })
		mux := http.NewServeMux()
		commandRoutes(mux, h.k, h.c)
		h.s = httptest.NewServer(mux)
	}
	t.Cleanup(h.s.Close)
	return h
}

// apply hands a start of hub in acme to the door and answers its id.
func (h *handover) apply() string {
	h.t.Helper()
	var q spec.EngineQueued
	if code := served(h.t, h.s, http.MethodPost, ApplyPath, startCmd("d"), &q); code != http.StatusOK {
		h.t.Fatalf("a Command for acme: %d, want it taken", code)
	}
	return q.ID
}

// ask is a worker's ask by queue for waiting up to wait, answered on the
// channel: the Command it was given, or the zero Command with its status.
type handed struct {
	code int
	cmd  spec.EngineCommand
}

func (h *handover) ask(queue, wait string) <-chan handed {
	h.t.Helper()
	out := make(chan handed, 1)
	go func() {
		var a handed
		a.code = served(h.t, h.s, http.MethodGet, PendingPath+"?fleet="+url.QueryEscape(queue)+"&wait="+wait, nil, &a.cmd)
		out <- a
	}()
	return out
}

// waiting blocks until a worker's ask by queue is parked on its wait: the
// door made the channel it waits on.
func (h *handover) waiting(queue string) {
	h.t.Helper()
	deadline := time.Now().Add(handoverBound)
	for {
		h.c.mu.Lock()
		_, ok := h.c.wake[queue]
		h.c.mu.Unlock()
		if ok {
			return
		}
		if time.Now().After(deadline) {
			h.t.Fatalf("no ask by %s came to wait within %s", queue, handoverBound)
		}
		runtime.Gosched()
	}
}

// answered waits for ch, failing with what for the bound.
func answered(t *testing.T, ch <-chan handed, what string) handed {
	t.Helper()
	select {
	case a := <-ch:
		return a
	case <-time.After(handoverBound):
		t.Fatalf("%s: no answer within %s, the ask still waits out its 50 s", what, handoverBound)
		return handed{}
	}
}

// done answers the Command id as a worker that applied it.
func (h *handover) done(id string) {
	h.t.Helper()
	if code := served(h.t, h.s, http.MethodPost, AppliedPath, spec.EngineApplied{Contract: spec.DoorVersion, ID: id}, nil); code != http.StatusOK {
		h.t.Fatalf("the worker's answer for %s: %d", id, code)
	}
}

// I3, the Own route: the worker on call of a fleet now owned has no
// Command to wait for, so its ask is answered "none" at once, and the Engine
// starts the owned worker without waiting out the 50 s.
//
// It fails when the worker on call's ask, made after the fleet is owned,
// waits its 50 s: it prints "no answer within 3s, the ask still waits out
// its 50 s".
//
// What it costs when this fails: no round for up to 52 s after every
// hand-over, and the first Command after it waits out the same time.
func TestI3TheWorkerOnCallOfAFleetNowOwnedIsToldNoneAtOnce(t *testing.T) {
	t.Parallel()
	h := newHandover(t, true)
	id := h.apply() // acme is not owned: put on call, the Command on its on-call queue
	onCall := spec.OnCallQueue("acme")
	if got := answered(t, h.ask(onCall, "1s"), "the worker on call's first ask"); got.code != http.StatusOK || got.cmd.ID != id {
		t.Fatalf("the worker on call's first ask: %d %+v, want the Command %s", got.code, got.cmd, id)
	}
	h.done(id)
	own := spec.EngineOwn{Contract: spec.DoorVersion, Name: "acme", File: acmeFile}
	if code := served(t, h.s, http.MethodPost, OwnPath, own, nil); code != http.StatusOK {
		t.Fatalf("owning acme: %d", code)
	}
	if got := answered(t, h.ask(onCall, "30s"), "the worker on call's ask after acme is owned"); got.code != http.StatusNoContent {
		t.Errorf("the worker on call's ask after acme is owned: %d %+v, want 204, none", got.code, got.cmd)
	}
}

// I3, a wait already open: owning the fleet ends the worker on call's wait
// that is open, not only the ones that come after.
//
// It fails when the open wait runs on: "no answer within 3s". (The ask may
// reach the door after the Own route has run; then it is the entry's check
// that answers, and the test holds the same.)
//
// What it costs when this fails: as above, for a worker on call that was
// already idle when its fleet was handed over, the usual one.
func TestI3AWaitOpenOnTheWorkerOnCallEndsWhenItsFleetIsOwned(t *testing.T) {
	t.Parallel()
	h := newHandover(t, true)
	onCall := spec.OnCallQueue("acme")
	id := h.apply()
	answered(t, h.ask(onCall, "1s"), "the worker on call's first ask")
	h.done(id)
	idle := h.ask(onCall, "30s") // the worker on call, asking again, with nothing for it
	own := spec.EngineOwn{Contract: spec.DoorVersion, Name: "acme", File: acmeFile}
	if code := served(t, h.s, http.MethodPost, OwnPath, own, nil); code != http.StatusOK {
		t.Fatalf("owning acme: %d", code)
	}
	if got := answered(t, idle, "the worker on call's wait, open when acme was owned"); got.code != http.StatusNoContent {
		t.Errorf("the worker on call's wait: %d %+v, want 204, none", got.code, got.cmd)
	}
}

// I3, H1: a Command put on an owned fleet's own queue wakes the worker on
// call that waits on the other queue, which takes it at once. Either worker
// takes what the fleet's callers hand, whichever queue took it.
//
// It fails when the worker on call keeps waiting while the Command is held:
// "no answer within 3s, the ask still waits out its 50 s".
//
// What it costs when this fails: the first Command after a hand-over waits
// out the worker on call's 50 s, past the 60 s bound on a loaded machine,
// and its caller is told no worker took it.
func TestI3ACommandOnAnOwnedFleetsOwnQueueWakesTheWorkerOnCall(t *testing.T) {
	t.Parallel()
	h := newHandover(t, false)
	onCall := spec.OnCallQueue("acme")
	id := h.apply()
	answered(t, h.ask(onCall, "1s"), "the worker on call's first ask")
	h.done(id)
	idle := h.ask(onCall, "30s")
	h.waiting(onCall)
	if _, err := h.k.Own(spec.Fleet{Name: "acme", File: acmeFile}); err != nil { // owned: the next Command goes to acme's own queue
		t.Fatal(err)
	}
	second := h.apply()
	if got := answered(t, idle, "the worker on call, waiting when a Command came to acme's own queue"); got.code != http.StatusOK || got.cmd.ID != second {
		t.Errorf("the worker on call was given %d %+v, want the Command %s", got.code, got.cmd, second)
	}
}

// I3, the owned worker takes what the worker on call left on its queue, at
// once, and both queues' Commands are handed one at a time.
//
// It holds today: it guards the stray queue while the hand-over is changed.
func TestI3TheOwnedWorkerTakesWhatWaitsOnTheOnCallQueue(t *testing.T) {
	t.Parallel()
	h := newHandover(t, false)
	answered(t, h.ask(spec.OnCallQueue("acme"), "0s"), "the worker on call's first ask") // it has asked: the door reads the roster for a worker
	first := h.apply()                                                                   // on call: the on-call queue
	if _, err := h.k.Own(spec.Fleet{Name: "acme", File: acmeFile}); err != nil {
		t.Fatal(err)
	}
	second := h.apply() // owned: acme's own queue
	var got []string
	for range 2 {
		a := answered(t, h.ask("acme", "1s"), "the owned worker's ask")
		if a.code != http.StatusOK {
			t.Fatalf("the owned worker's ask: %d, want a Command", a.code)
		}
		got = append(got, a.cmd.ID)
	}
	slices.Sort(got)
	if want := []string{first, second}; !slices.Equal(got, slices.Sorted(slices.Values(want))) {
		t.Errorf("the owned worker took %v, want both %v", got, want)
	}
	if a := answered(t, h.ask("acme", "0s"), "the owned worker's ask with none left"); a.code != http.StatusNoContent {
		t.Errorf("the owned worker's ask with none left: %d, want 204", a.code)
	}
}

// I1: every Command on a fleet's queues, whichever queue and whether or not
// the fleet is owned since, is answered by the bound if no worker takes it:
// not taken, with not ready's code.
//
// It holds today: it guards the bound while the queues are woken together.
func TestI1ACommandNoWorkerTakesIsAnsweredAtTheBound(t *testing.T) {
	t.Parallel()
	h := newHandover(t, false)
	answered(t, h.ask(spec.OnCallQueue("acme"), "0s"), "the worker on call's first ask")
	onCall := h.apply() // the on-call queue
	if _, err := h.k.Own(spec.Fleet{Name: "acme", File: acmeFile}); err != nil {
		t.Fatal(err)
	}
	own := h.apply() // acme's own queue: the worker on call handed just now (take reads the roster)
	*h.now = h.now.Add(spec.EngineCommandBound + time.Second)
	for name, id := range map[string]string{"on the on-call queue": onCall, "on the fleet's own queue": own} {
		var a spec.EngineApplied
		if code := served(t, h.s, http.MethodGet, AppliedPath+"/"+id, nil, &a); code != http.StatusOK || a.Code != 4 ||
			len(a.Actions) != 1 || a.Actions[0].Outcome != spec.EngineActionNotTaken {
			t.Errorf("a Command %s, taken by none: %d %+v, want not taken, code 4", name, code, a)
		}
	}
}
