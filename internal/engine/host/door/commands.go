package door

// The Command call: an acting command hands its Command to the engine,
// which holds it until the fleet's worker takes it, and holds what the
// worker did until the command takes that. The engine plans and applies
// nothing here; it hands on. A fleet has a worker while one asks for its
// Commands, or asked within workerGone; a fleet not owned is put on call,
// a worker started for its Commands alone, which makes no round. A Command no worker took within
// spec.EngineCommandBound, the command's own wait, is let go untaken and
// answered "not ready": a worker that asks later never applies what its
// caller was told was not done.

import (
	"cmp"
	"crypto/rand"
	"errors"
	"fmt"
	"net/http"
	"strings"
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
// done is closed.
type held struct {
	cmd     spec.EngineCommand
	at      time.Time
	done    chan struct{}
	applied spec.EngineApplied
	ends    bool // the engine ends once this Command's answer is taken
	// by is the queue whose worker took it, "" while none has: that
	// worker answers it, or the door does once that worker ended (Ended).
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
	// applied, where set, is told the fleet of each Command answered, before
	// its caller is: the Engine's reading of it is behind from then.
	applied func(fleet string)
}

func newCommands(now func() time.Time) *commands {
	return &commands{now: now, byID: map[string]*held{}, queue: map[string][]*held{},
		asked: map[string]time.Time{}, asking: map[string]int{}, wake: map[string]chan struct{}{}, exitIn: machineExit}
}

// commandRoutes adds the Command call's four routes to mux, its Commands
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
		if !waited(r, h.done) {
			answer(w, http.StatusAccepted, spec.EngineQueued{Contract: spec.DoorVersion, ID: h.cmd.ID})
			return
		}
		answer(w, http.StatusOK, h.applied)
		if h.ends {
			c.stop()
		}
	})
	mux.HandleFunc("GET "+PendingPath, func(w http.ResponseWriter, r *http.Request) {
		fleet := r.URL.Query().Get(spec.EngineFleetQuery)
		cmd, ok := c.next(r, fleet, func() string { return strays(k, fleet) })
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
		switch err := c.answer(m); {
		case errors.Is(err, ErrUnknown):
			refuse(w, http.StatusNotFound, err)
		case err != nil:
			refuse(w, http.StatusConflict, err)
		default:
			answer(w, http.StatusOK, spec.EngineQueued{Contract: spec.DoorVersion, ID: m.ID})
		}
	})
}

// hold takes m: the machine's Command, fleet "", as the engine's own
// (machine.go), any other for its fleet's worker.
func (c *commands) hold(m spec.EngineCommand, k Keeper) (string, error) {
	if m.Fleet == "" {
		return c.takeMachine(m, k.Owned())
	}
	return c.take(m, k)
}

// owns is whether k owns fleet, with the roster file, where one is named,
// and since when: a worker owned since is on its way, as if it asked then.
func owns(k Keeper, fleet, file string) (bool, time.Time) {
	for _, f := range k.Owned() {
		if f.Name == fleet && (file == "" || f.File == file) {
			return true, f.Since
		}
	}
	return false, time.Time{}
}

// take holds m for its fleet's worker and answers its id. A fleet k does
// not own, with the roster m names, is put on call (Keeper.OnCall), whose
// worker is on its way, and m is held for that worker alone
// (spec.OnCallQueue): the fleet's own worker, let go and ending, never
// takes it. Refused, as spec.ErrEngineNoWorker, where the fleet
// can't be put on call, or an owned fleet's worker does not ask for it.
func (c *commands) take(m spec.EngineCommand, k Keeper) (string, error) {
	owned, since := owns(k, m.Fleet, m.File)
	called := false
	if !owned && m.File != "" {
		if err := k.OnCall(m.Fleet, m.File, m.Env); err != nil {
			return "", fmt.Errorf("%w: it does not own %s, and can't put it on call: %w", spec.ErrEngineNoWorker, m.Fleet, err)
		}
		owned, called = true, true
	}
	m.Env = nil // the worker's, not the Command's: never handed on
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.now()
	c.expire(now)
	c.forget(now)
	switch {
	case !owned:
		return "", fmt.Errorf("%w: it does not own %s from %s", spec.ErrEngineNoWorker, m.Fleet, cmp.Or(m.File, "any roster"))
	case !called && c.asking[m.Fleet]+c.asking[spec.OnCallQueue(m.Fleet)] == 0 && now.Sub(latest(latest(c.asked[m.Fleet], c.asked[spec.OnCallQueue(m.Fleet)]), since)) > workerGone:
		return "", fmt.Errorf("%w: no worker for %s has asked since %s", spec.ErrEngineNoWorker, m.Fleet, workerGone)
	}
	m.ID = rand.Text()
	h := &held{cmd: m, at: now, done: make(chan struct{})}
	c.byID[m.ID] = h
	queue := m.Fleet
	if called {
		queue = spec.OnCallQueue(m.Fleet) // its worker on call's alone
	}
	c.queue[queue] = append(c.queue[queue], h)
	// Either of the fleet's workers alive may be the one to take it: the
	// worker on call of a fleet owned since takes the fleet's own queue too
	// (strays), so both waits end, not only the one of the queue written.
	c.wakeUp(m.Fleet)
	c.wakeUp(spec.OnCallQueue(m.Fleet))
	return m.ID, nil
}

// wakeUp ends every wait of queue's worker for a Command, so it looks
// again; c.mu is held.
func (c *commands) wakeUp(queue string) {
	if ch, ok := c.wake[queue]; ok {
		close(ch)
		delete(c.wake, queue)
	}
}

// owned is told that fleet is owned now: its worker on call, waiting for a
// Command, looks again, and with none waiting for it ends (next).
func (c *commands) owned(fleet string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.wakeUp(spec.OnCallQueue(fleet))
}

// strays is the other queue of an owned fleet whose worker asks for
// queue: the worker on call's for the fleet's own worker, and the fleet's
// own for its worker on call, which runs until it ends of itself (the
// Engine ends no worker on call mid-apply) and holds the owned worker's
// start until then. Either worker alive takes what the fleet's callers
// handed, whichever queue took it. "" where k owns the fleet not: a
// fleet's worker let go and ending takes nothing put on call.
func strays(k Keeper, queue string) string {
	fleet, onCall := strings.CutSuffix(queue, spec.OnCallQueue(""))
	if owned, _ := owns(k, fleet, ""); !owned {
		return ""
	}
	if onCall {
		return fleet
	}
	return spec.OnCallQueue(fleet)
}

// latest is the later of a and b.
func latest(a, b time.Time) time.Time {
	if b.After(a) {
		return b
	}
	return a
}

// next is the next Command for fleet's worker, waiting for one as r's
// wait says: false where none came. Where strays, read again at each look,
// names a queue, the other queue of a fleet now owned, its Commands are
// the worker's too: owning the fleet ends the worker on call, which would
// never take them. A worker on call of a fleet owned is answered none at
// once where neither queue holds one, so it ends and the owned fleet's
// worker, which can't start before, starts. The Command handed out is the
// asker's to answer (held.by).
func (c *commands) next(r *http.Request, fleet string, strays func() string) (spec.EngineCommand, bool) {
	onCall := strings.HasSuffix(fleet, spec.OnCallQueue(""))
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
		other := strays()
		c.mu.Lock()
		c.expire(c.now())
		for _, name := range []string{fleet, other} {
			if q := c.queue[name]; name != "" && len(q) > 0 {
				if r.Context().Err() != nil {
					c.mu.Unlock()
					return spec.EngineCommand{}, false // the asker is gone: the Command waits for the next
				}
				h := q[0]
				c.queue[name] = q[1:]
				h.by = fleet
				c.mu.Unlock()
				return h.cmd, true
			}
		}
		if onCall && other != "" {
			c.mu.Unlock()
			return spec.EngineCommand{}, false
		}
		ch, ok := c.wake[fleet]
		if !ok {
			ch = make(chan struct{})
			c.wake[fleet] = ch
		}
		c.mu.Unlock()
		if !waited(r, ch) {
			return spec.EngineCommand{}, false
		}
	}
}

// find is the Command held as id.
func (c *commands) find(id string) (*held, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.expire(c.now())
	h, ok := c.byID[id]
	return h, ok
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
	if c.applied != nil && h.cmd.Fleet != "" {
		c.applied(h.cmd.Fleet)
	}
	close(h.done)
	return nil
}

// ended answers each Command queue's worker took and did not answer, that
// worker ended (why): not ready, each "not answered", since it may be
// partly applied and nobody applies it again.
func (c *commands) ended(queue, why string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, h := range c.byID {
		if h.by != queue || h.applied.ID != "" {
			continue
		}
		h.applied = spec.EngineApplied{Contract: spec.DoorVersion, ID: h.cmd.ID, Code: ending.Code(ending.NotReady),
			Actions: []spec.EngineAction{{Action: h.cmd.Command, Outcome: spec.EngineActionNotAnswered,
				Reason: fmt.Sprintf("its worker ended (%s) before it said it is done, so it may be partly applied", why)}}}
		if c.applied != nil && h.cmd.Fleet != "" {
			c.applied(h.cmd.Fleet)
		}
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
					Reason: fmt.Sprintf("no worker took it within %s, so nothing of it was applied", spec.EngineCommandBound)}}}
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
func waited(r *http.Request, ch <-chan struct{}) bool {
	wait, err := time.ParseDuration(r.URL.Query().Get("wait"))
	if err != nil || wait < 0 {
		wait = 0
	}
	select {
	case <-ch:
		return true
	default:
	}
	t := time.NewTimer(min(wait, spec.EngineWaitMost))
	defer t.Stop()
	select {
	case <-ch:
		return true
	case <-t.C:
		return false
	case <-r.Context().Done():
		return false
	}
}
