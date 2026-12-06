package claude

import (
	"context"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// A Lister answers List for many callers at once: one call per home per
// TTL, and callers that ask while one runs wait for it instead of starting
// their own (the view reads the list once per request behind a
// 2-second cache, so twenty open pages are one claude, not twenty).
type Lister struct {
	Run Runner
	// Alive is List's alive: proc.Alive, or nil to keep every unlisted record.
	Alive spec.Liveness
	Homes func() []Home
	TTL   time.Duration
	Now   func() time.Time

	g  singleflight.Group
	mu sync.Mutex
	at time.Time
	v  *Listing
}

// List is the cached listing, or a fresh one when it is older than TTL. A
// caller whose context ends stops waiting; the call it waited on finishes
// for the others, under its own CallTimeout.
func (l *Lister) List(ctx context.Context) Listing {
	now := l.now()
	l.mu.Lock()
	if l.v != nil && now.Sub(l.at) < l.TTL {
		v := *l.v
		l.mu.Unlock()
		return v
	}
	l.mu.Unlock()
	ch := l.g.DoChan("list", func() (any, error) {
		v := List(context.WithoutCancel(ctx), l.Run, l.Alive, l.Homes())
		l.mu.Lock()
		l.v, l.at = &v, l.now()
		l.mu.Unlock()
		return v, nil
	})
	select {
	case r := <-ch:
		v, _ := r.Val.(Listing)
		return v
	case <-ctx.Done():
		return Listing{Unread: []string{"claude agents --json: " + ctx.Err().Error()}}
	}
}

func (l *Lister) now() time.Time {
	if l.Now != nil {
		return l.Now()
	}
	return time.Now()
}
