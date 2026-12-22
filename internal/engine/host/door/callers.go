package door

import (
	"fmt"
	"net/http"
	"sync"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// callers is who calls the door: each call open now, a reader following the
// commits among them, and when the last one ended. The Engine's own calls,
// a loop's inside it among them, and its workers' are left out, and so is
// "are you up", which asks for nothing. A read of the Engine's own run that
// is open now is no reason to stay either, since it asks what the reasons
// are: asked leaves it out, and hold waits for it.
type callers struct {
	mu sync.Mutex
	// own is whether a call with these headers is this process's own, nil
	// for none.
	own  func(http.Header) bool
	now  func() time.Time
	open map[string]int
	last time.Time
	seen time.Time // last, as the last asked read it
	// writes is the Engine's own calls open now that write a row.
	writes int
	// looks is the callers' reads of the Engine's own run open now.
	looks int
	// held is open while calls wait to be let in, nil while they are let
	// in at once, and gone whether they never will be.
	held chan struct{}
	gone bool
}

func newCallers(now func() time.Time) *callers {
	return &callers{now: now, open: map[string]int{}}
}

// count is next with its calls counted.
func (c *callers) count(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == UpPath {
			next.ServeHTTP(w, r)
			return
		}
		who := asker(r.Header.Get(spec.EngineAskerHeader))
		own := who == WorkerAsker || c.own != nil && c.own(r.Header)
		look := !own && r.URL.Path == spec.EngineOwnRunPath
		if !c.enter(r, who, own, look) {
			refuse(w, http.StatusServiceUnavailable, fmt.Errorf("%w: it is stopping, since nothing needed it", spec.ErrEngineDown))
			return
		}
		defer func() {
			c.mu.Lock()
			defer c.mu.Unlock()
			if own {
				if r.Method != http.MethodGet {
					c.writes--
				}
				return
			}
			if look {
				c.looks--
			} else if c.open[who]--; c.open[who] == 0 {
				delete(c.open, who)
			}
			c.last = c.now()
		}()
		next.ServeHTTP(w, r)
	})
}

// enter counts r, by who, as open, once calls are let in: false where the
// Engine is stopping, or r's caller left while it waited.
func (c *callers) enter(r *http.Request, who string, own, look bool) bool {
	c.mu.Lock()
	for c.held != nil {
		held := c.held
		c.mu.Unlock()
		select {
		case <-held:
		case <-r.Context().Done():
			return false
		}
		c.mu.Lock()
	}
	defer c.mu.Unlock()
	switch {
	case c.gone:
		return false
	case look:
		c.looks++
	case !own:
		c.open[who]++
	case r.Method != http.MethodGet:
		c.writes++
	}
	return true
}

// hold has each call from now on wait at the door until letIn, so what the
// fleets hold is read with nothing changing it. It is false, and holds
// none, where a call is open that is a caller's, a read of the Engine's own
// run among them, or writes a row, or one
// ended since the last asked.
func (c *callers) hold() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.open) > 0 || c.looks > 0 || c.writes > 0 || c.last.After(c.seen) || c.held != nil {
		return false
	}
	c.held = make(chan struct{})
	return true
}

// letIn ends a hold: the calls that waited go on, or, with gone, are told
// that the Engine is down, as every later one is.
func (c *callers) letIn(gone bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.held != nil {
		close(c.held)
		c.held = nil
	}
	c.gone = gone
}

// asked is one caller with a call open now, by the name it gives itself, ""
// for none, a read of the Engine's own run left out, and when the last call that ended did, zero for none yet.
func (c *callers) asked() (open string, last time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for who := range c.open {
		if open == "" || who < open {
			open = who
		}
	}
	c.seen = c.last
	return open, c.last
}
