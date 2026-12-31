package process

// Whether the Engine is connected. Its connections are the ones a write was
// granted on: who reads is anyone, and not every system names a socket's
// other end.

import (
	"context"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

type engine struct {
	mu   sync.Mutex
	open int
	away time.Time // since when none of its connections is open
	// settled are the databases whose settings it last said are right
	// (spec.DatabaseSettled), and none while it is away.
	settled map[string]bool
}

type connectionKey struct{}

// wrote marks ctx's connection as the Engine's.
func (e *engine) wrote(ctx context.Context) {
	c, ok := ctx.Value(connectionKey{}).(*connection)
	if !ok {
		return
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if c.gone != nil || c.closed {
		return
	}
	e.open++
	c.gone = func() {
		e.mu.Lock()
		defer e.mu.Unlock()
		if e.open--; e.open == 0 {
			e.away = time.Now().UTC()
			e.settled = nil
		}
	}
}

// close ends what c counted for.
func (e *engine) close(c *connection) {
	e.mu.Lock()
	gone := c.gone
	c.gone, c.closed = nil, true
	e.mu.Unlock()
	if gone != nil {
		gone()
	}
}

// awaySince is zero while the Engine is connected.
func (e *engine) awaySince() time.Time {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.open > 0 {
		return time.Time{}
	}
	return e.away
}

// says puts on every answer of next whether the Engine is connected and how
// many events wait to be taken in.
func (e *engine) says(waiting func() (int, error), next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if away := e.awaySince(); !away.IsZero() {
			w.Header().Set(spec.DatabaseEngineAwayHeader, away.Format(time.RFC3339Nano))
		}
		n, err := waiting()
		events := strconv.Itoa(n)
		if err != nil {
			events = spec.DatabaseEventsUnread
		}
		w.Header().Set(spec.DatabaseEventsHeader, events)
		next.ServeHTTP(w, r)
	})
}
