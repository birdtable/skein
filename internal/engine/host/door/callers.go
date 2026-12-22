package door

import (
	"net/http"
	"sync"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// callers is who calls the door: each call open now, a reader following the
// commits among them, and when the last one ended. The Engine's own calls,
// its workers' and its check of its own door, are left out, and so is "are
// you up", which asks for nothing.
type callers struct {
	mu   sync.Mutex
	now  func() time.Time
	open map[string]int
	last time.Time
}

func newCallers(now func() time.Time) *callers {
	return &callers{now: now, open: map[string]int{}}
}

// count is next with its calls counted.
func (c *callers) count(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		who := asker(r.Header.Get(spec.EngineAskerHeader))
		if who == WorkerAsker || who == spec.EngineProgram || r.URL.Path == UpPath {
			next.ServeHTTP(w, r)
			return
		}
		c.mu.Lock()
		c.open[who]++
		c.mu.Unlock()
		defer func() {
			c.mu.Lock()
			defer c.mu.Unlock()
			if c.open[who]--; c.open[who] == 0 {
				delete(c.open, who)
			}
			c.last = c.now()
		}()
		next.ServeHTTP(w, r)
	})
}

// asked is one caller with a call open now, by the name it gives itself, ""
// for none, and when the last call that ended did, zero for none yet.
func (c *callers) asked() (open string, last time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for who := range c.open {
		if open == "" || who < open {
			open = who
		}
	}
	return open, c.last
}
