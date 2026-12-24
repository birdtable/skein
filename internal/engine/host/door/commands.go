package door

// The Command call: an acting command hands its Command to the engine,
// which holds it until the fleet's worker takes it, and holds what the
// worker did until the command takes that. The engine plans and applies
// nothing here; it hands on. A fleet has a worker while one asks for its
// Commands, asked within workerGone, or is applying one it took; a fleet not owned is
// given one by its first Command (Keeper.Reach), the same worker, which
// makes no round until the engine owns the fleet and says so in answer to
// its ask (keeping). A Command no worker took within
// spec.EngineCommandBound, the command's own wait, is let go untaken and
// answered "not ready": a worker that asks later never applies what its
// caller was told was not done.

import (
	"cmp"
	"crypto/rand"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// The Command call's paths.
const (
	ApplyPath   = spec.EngineApplyPath
	AppliedPath = spec.EngineAppliedPath
	PendingPath = spec.EnginePendingPath
	LandedPath  = spec.EngineLandedPath
)

const (
	// workerGone is how long after its last ask a fleet's worker is taken
	// to be gone: a wait at its longest and a round's slack.
	workerGone = spec.EngineWaitMost + 25*time.Second
	// holdFor is how long a Command, and what was done with it, is held for a
	// caller that does not come back for it.
	holdFor = spec.EngineCommandHeld
)

// The Command call's refusals: an answer for a Command the engine never
// took, or took an answer for already.
var (
	ErrUnknown  = errors.New("no Command of that id is held")
	ErrAnswered = errors.New("that Command has its answer already")
)

// A held Command, from when it was taken, and what was done with it once
// done is closed. Until then landed is what its worker said it did so far,
// said how many of those its caller was answered with, and more is closed,
// and made again, as landed grows.
type held struct {
	cmd     spec.EngineCommand
	at      time.Time
	done    chan struct{}
	applied spec.EngineApplied
	landed  []spec.EngineAction
	said    int
	more    chan struct{}
	ends    bool // the engine ends once this Command's answer is taken
	// by is the fleet whose worker took it, "" while none has: that
	// worker answers it, or the door does once that worker ended (ended).
	by string
}

// commands is the Commands the engine holds, by id and by fleet in the
// order taken, and when each fleet's worker last asked.
type commands struct {
	mu     sync.Mutex
	now    func() time.Time
	byID   map[string]*held
	queue  map[string][]*held
	asked  map[string]time.Time
	asking map[string]int
	wake   map[string]chan struct{}
	// stop ends the engine, nil where it takes no machine Command, and
	// exitIn is how long after one it waits for the answer to be taken.
	stop   func()
	exitIn time.Duration
	// changed, where set, is told of a fleet a Command did something to, before
	// its caller is told so.
	changed func(fleet string)
}

// tells has c tell changed of each fleet a Command did something to.
func (c *commands) tells(changed func(fleet string)) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.changed = changed
}

// did tells of h's fleet; c.mu is held, which changed never waits for.
func (c *commands) did(h *held) {
	if c.changed != nil && h.cmd.Fleet != "" {
		c.changed(h.cmd.Fleet)
	}
}

func newCommands(now func() time.Time) *commands {
	return &commands{now: now, byID: map[string]*held{}, queue: map[string][]*held{},
		asked: map[string]time.Time{}, asking: map[string]int{}, wake: map[string]chan struct{}{}, exitIn: machineExit}
}

// commandRoutes adds the Command call's five routes to mux, its Commands
// for the fleets k owns.
func commandRoutes(mux *http.ServeMux, k Keeper, c *commands) {
	mux.HandleFunc("POST "+ApplyPath, func(w http.ResponseWriter, r *http.Request) {
		var m spec.EngineCommand
		if !read(w, r, &m, &m.Contract) {
			return
		}
		if m.Command == "" || m.Plan == "" {
			refuse(w, http.StatusBadRequest, errors.New("a Command names its command and the digest of its plan"))
			return
		}
		id, err := c.hold(m, k)
		if err != nil {
			refuse(w, http.StatusConflict, err)
			return
		}
		answer(w, http.StatusOK, spec.EngineQueued{Contract: spec.DoorVersion, ID: id})
	})
	mux.HandleFunc("GET "+AppliedPath+"/{id}", func(w http.ResponseWriter, r *http.Request) {
		h, ok := c.find(r.PathValue("id"))
		if !ok {
			refuse(w, http.StatusNotFound, ErrUnknown)
			return
		}
		if !waited(r, h.done, c.unsaid(h)) || !isDone(h) {
			answer(w, http.StatusAccepted, spec.EngineQueued{Contract: spec.DoorVersion, ID: h.cmd.ID, Landed: c.say(h)})
			return
		}
		answer(w, http.StatusOK, h.applied)
		if h.ends {
			c.stop()
		}
	})
	mux.HandleFunc("GET "+PendingPath, func(w http.ResponseWriter, r *http.Request) {
		cmd, ok := c.next(r, r.URL.Query().Get(spec.EngineFleetQuery), k)
		if !ok {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		answer(w, http.StatusOK, cmd)
	})
	mux.HandleFunc("POST "+AppliedPath, func(w http.ResponseWriter, r *http.Request) {
		var m spec.EngineApplied
		if !read(w, r, &m, &m.Contract) {
			return
		}
		toldOf(w, m.ID, c.answer(m))
	})
	mux.HandleFunc("POST "+LandedPath, func(w http.ResponseWriter, r *http.Request) {
		var m spec.EngineLanded
		if !read(w, r, &m, &m.Contract) {
			return
		}
		toldOf(w, m.ID, c.land(m))
	})
}

// toldOf answers a worker's word of the Command id, err what came of it.
func toldOf(w http.ResponseWriter, id string, err error) {
	switch {
	case errors.Is(err, ErrUnknown):
		refuse(w, http.StatusNotFound, err)
	case err != nil:
		refuse(w, http.StatusConflict, err)
	default:
		answer(w, http.StatusOK, spec.EngineQueued{Contract: spec.DoorVersion, ID: id})
	}
}

// hold takes m: the machine's Command, fleet "", as the engine's own
// (machine.go), any other for its fleet's worker.
func (c *commands) hold(m spec.EngineCommand, k Keeper) (string, error) {
	if m.Fleet == "" {
		return c.takeMachine(m, k.Owned())
	}
	return c.take(m, k)
}

// owns is whether k owns fleet, with the roster file, where one is named.
func owns(k Keeper, fleet, file string) bool {
	_, ok := ownedSince(k, fleet, file)
	return ok
}

// ownedSince is when k took fleet, with the roster file, where one is named: false
// where it does not own it.
func ownedSince(k Keeper, fleet, file string) (time.Time, bool) {
	for _, f := range k.Owned() {
		if f.Name == fleet && (file == "" || f.File == file) {
			return f.Since, true
		}
	}
	return time.Time{}, false
}

// take holds m for its fleet's worker and answers its id. A fleet k does
// not own, with the roster m names, is given a worker where it has none
// (Keeper.Reach), and m is held for it with its caller's environment; an
// owned fleet's worker has its own. Refused, as spec.ErrEngineNoWorker,
// where the fleet can't be given one, or an owned fleet's worker does not
// ask for it: one that has not asked yet is given workerGone from when the
// fleet was taken, as an engine that just started took each on its list.
func (c *commands) take(m spec.EngineCommand, k Keeper) (string, error) {
	since, owned := ownedSince(k, m.Fleet, m.File)
	reached := false
	switch {
	case owned:
		m.Env = nil // its worker's own is what it runs in
	case m.File != "":
		if err := k.Reach(m.Fleet, m.File, m.Env); err != nil {
			return "", fmt.Errorf("%w: it does not own %s, and can't give it a loop: %w", spec.ErrEngineNoWorker, m.Fleet, err)
		}
		reached = true
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.now()
	c.expire(now)
	c.forget(now)
	asked, ever := c.asked[m.Fleet]
	if asked.Before(since) {
		asked = since
	}
	switch {
	case !owned && !reached:
		return "", fmt.Errorf("%w: it does not own %s from %s", spec.ErrEngineNoWorker, m.Fleet, cmp.Or(m.File, "any roster"))
	case !owned || c.asking[m.Fleet] > 0 || now.Sub(asked) <= workerGone || c.atWork(m.Fleet):
	case !ever:
		return "", fmt.Errorf("%w: no loop for %s has asked yet, and the Engine took the fleet more than %s ago", spec.ErrEngineNoWorker, m.Fleet, workerGone)
	default:
		return "", fmt.Errorf("%w: no loop for %s has asked in the last %s", spec.ErrEngineNoWorker, m.Fleet, workerGone)
	}
	m.ID = rand.Text()
	h := &held{cmd: m, at: now, done: make(chan struct{})}
	c.byID[m.ID] = h
	c.queue[m.Fleet] = append(c.queue[m.Fleet], h)
	c.wakes(m.Fleet)
	return m.ID, nil
}

// given counts fleet's worker as having asked now: its fleet was handed
// over, or its loop starts (Door.Began), and that loop has not asked yet.
func (c *commands) given(fleet string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.asked[fleet] = c.now()
}

// wakes ends the wait of fleet's worker, which looks again; c.mu is held.
func (c *commands) wakes(fleet string) {
	if ch, ok := c.wake[fleet]; ok {
		close(ch)
		delete(c.wake, fleet)
	}
}

// keeping is what fleet's worker is told where it asked with another word
// than k's for whether the fleet is kept (spec.EngineKeptQuery), and false
// where it asked with k's, or with none. It is read from k at each ask and
// each wake, so a change is told however long the worker was at a Command,
// and however often it moved meanwhile.
func keeping(r *http.Request, k Keeper, fleet string) (spec.EngineCommand, bool) {
	took, err := strconv.ParseBool(r.URL.Query().Get(spec.EngineKeptQuery))
	if err != nil || took == owns(k, fleet, "") {
		return spec.EngineCommand{}, false
	}
	says := spec.EngineSaysKept
	if took {
		says = spec.EngineSaysNotKept
	}
	return spec.EngineCommand{Contract: spec.DoorVersion, Fleet: fleet, Command: says}, true
}

// next is the next Command for fleet's worker, or k's word on whether the
// fleet is kept where r's is another (keeping), waiting for one as r's wait
// says: false where neither came. The Command handed out is the asker's
// to answer (held.by); an asker gone before it is handed one leaves it
// queued for the next.
func (c *commands) next(r *http.Request, fleet string, k Keeper) (spec.EngineCommand, bool) {
	c.mu.Lock()
	c.asking[fleet]++
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		c.asking[fleet]--
		c.asked[fleet] = c.now()
		c.mu.Unlock()
	}()
	for {
		c.mu.Lock()
		ch, ok := c.wake[fleet]
		if !ok {
			ch = make(chan struct{})
			c.wake[fleet] = ch
		}
		c.mu.Unlock()
		// read after ch is made, so a change after the reading closes it, and
		// with c.mu let go, which k's own lock is never waited for under
		if told, ok := keeping(r, k, fleet); ok {
			return told, true
		}
		c.mu.Lock()
		c.expire(c.now())
		if q := c.queue[fleet]; len(q) > 0 {
			if r.Context().Err() != nil {
				c.mu.Unlock()
				return spec.EngineCommand{}, false
			}
			h := q[0]
			c.queue[fleet] = q[1:]
			h.by = fleet
			c.mu.Unlock()
			return h.cmd, true
		}
		c.mu.Unlock()
		if !waited(r, ch, nil) {
			return spec.EngineCommand{}, false
		}
	}
}

// atWork is whether fleet's worker holds a Command it took and has not
// answered: it asks for the next only once it has, so it is not gone while
// it applies one, however long that takes. Called with c.mu held.
func (c *commands) atWork(fleet string) bool {
	for _, h := range c.byID {
		if h.by == fleet && h.applied.ID == "" {
			return true
		}
	}
	return false
}

// find is the Command held as id.
func (c *commands) find(id string) (*held, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.expire(c.now())
	h, ok := c.byID[id]
	return h, ok
}

// isDone is whether h has its answer.
func isDone(h *held) bool {
	select {
	case <-h.done:
		return true
	default:
		return false
	}
}

// land holds what a worker did so far with its Command, and wakes the
// caller that waits on it: nothing where it says no more than it said.
func (c *commands) land(m spec.EngineLanded) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	h, ok := c.byID[m.ID]
	switch {
	case !ok:
		return ErrUnknown
	case h.applied.ID != "":
		return ErrAnswered
	case len(m.Actions) <= len(h.landed):
		return nil
	}
	h.landed = m.Actions
	c.did(h)
	if h.more != nil {
		close(h.more)
		h.more = nil
	}
	return nil
}

// unsaid is closed once h has landed more than its caller was told.
func (c *commands) unsaid(h *held) <-chan struct{} {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(h.landed) > h.said {
		now := make(chan struct{})
		close(now)
		return now
	}
	if h.more == nil {
		h.more = make(chan struct{})
	}
	return h.more
}

// say is what h has landed, which its caller is told now.
func (c *commands) say(h *held) []spec.EngineAction {
	c.mu.Lock()
	defer c.mu.Unlock()
	h.said = len(h.landed)
	return h.landed
}

// answer holds what a worker did with its Command, once.
func (c *commands) answer(m spec.EngineApplied) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	h, ok := c.byID[m.ID]
	switch {
	case !ok:
		return ErrUnknown
	case h.applied.ID != "":
		return ErrAnswered
	}
	m.Contract = spec.DoorVersion
	h.applied = m
	c.did(h)
	close(h.done)
	return nil
}

// ended answers each Command fleet's worker took and did not answer, that
// worker ended (why): not ready, each "not answered", since it may be
// partly applied and nobody applies it again.
func (c *commands) ended(fleet, why string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, h := range c.byID {
		if h.by != fleet || h.applied.ID != "" {
			continue
		}
		h.applied = spec.EngineApplied{Contract: spec.DoorVersion, ID: h.cmd.ID, Code: ending.Code(ending.NotReady),
			Actions: []spec.EngineAction{{Action: h.cmd.Command, Outcome: spec.EngineActionNotAnswered,
				Reason: fmt.Sprintf("its loop ended (%s) before it said it is done, so it may be partly applied", why)}}}
		c.did(h)
		close(h.done)
	}
}

// expire answers each Command no worker took within
// spec.EngineCommandBound as not taken, with not ready's exit code, and
// takes it from its fleet's queue; c.mu is held.
func (c *commands) expire(now time.Time) {
	for fleet, q := range c.queue {
		live := q[:0]
		for _, h := range q {
			if now.Sub(h.at) < spec.EngineCommandBound {
				live = append(live, h)
				continue
			}
			h.applied = spec.EngineApplied{Contract: spec.DoorVersion, ID: h.cmd.ID, Code: ending.Code(ending.NotReady),
				Actions: []spec.EngineAction{{Action: h.cmd.Command, Outcome: spec.EngineActionNotTaken,
					Reason: fmt.Sprintf("no loop took it within %s, so nothing of it was applied", spec.EngineCommandBound)}}}
			close(h.done)
		}
		c.queue[fleet] = live
	}
}

// forget lets go of what is held past holdFor, a Command a worker never took
// among them; c.mu is held.
func (c *commands) forget(now time.Time) {
	for id, h := range c.byID {
		if now.Sub(h.at) > holdFor {
			delete(c.byID, id)
		}
	}
	for fleet, q := range c.queue {
		live := q[:0]
		for _, h := range q {
			if _, ok := c.byID[h.cmd.ID]; ok {
				live = append(live, h)
			}
		}
		c.queue[fleet] = live
	}
}

// waited is whether ch closed within r's wait, at most
// spec.EngineWaitMost; a wait that is not a duration is none.
func waited(r *http.Request, ch, or <-chan struct{}) bool {
	wait, err := time.ParseDuration(r.URL.Query().Get("wait"))
	if err != nil || wait < 0 {
		wait = 0
	}
	select {
	case <-ch:
		return true
	case <-or:
		return true
	default:
	}
	t := time.NewTimer(min(wait, spec.EngineWaitMost))
	defer t.Stop()
	select {
	case <-ch:
		return true
	case <-or:
		return true
	case <-t.C:
		return false
	case <-r.Context().Done():
		return false
	}
}
