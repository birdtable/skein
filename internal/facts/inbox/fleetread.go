package inbox

// A read of a fleet asks after each agent's held notes in several places:
// its count, the notes status lists, the watch's waiting and the plan's
// held. Each was a call to the Engine, so a send, an up and every round of
// the worker asked the Engine three or four times an agent. Within a read
// begun with ReadOnce, every agent's held notes come from one list of the
// fleet's, read on the first ask and again after a write to any inbox of
// the fleet.

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// A Marked is a held note and its mark.
type Marked struct {
	Note
	Mark int
}

// A Lister is a Store that reads every agent's held notes of a fleet in one
// call, each agent's by mark, Redelivered set as Held sets it.
// ErrNoList is a Store that cannot, whose reads ask each agent's instead.
type Lister interface {
	HeldAll(d paths.Dirs, project string) (map[string][]Marked, error)
}

// ErrNoList is a Store whose fleet's notes are read one agent at a time.
var ErrNoList = errors.New("this inbox reads one agent's notes a call")

// fleetRead is one fleet's read begun with ReadOnce: how many readers hold
// it, the list read, and the writes since it began (gen), so a list read
// across a write is not kept.
type fleetRead struct {
	n      int
	gen    int
	loaded bool
	held   map[string][]Marked
	err    error
	single bool // the Store cannot list the fleet: each agent read alone
}

var reads = struct { //nolint:gochecknoglobals // the reads begun in this process, as the wired Store is the process's
	sync.Mutex
	by map[[2]string]*fleetRead
}{by: map[[2]string]*fleetRead{}}

// ReadOnce begins a read of project's inboxes under d's state folder, and
// returns its end: until then, every Held of an agent of the fleet is
// answered from one list of the fleet's notes, read on the first and again
// after any write to the fleet's inboxes. Reads begun together share it.
func ReadOnce(d paths.Dirs, project string) (end func()) {
	k := [2]string{d.State, project}
	reads.Lock()
	r := reads.by[k]
	if r == nil {
		r = &fleetRead{}
		reads.by[k] = r
	}
	r.n++
	reads.Unlock()
	var once sync.Once
	return func() {
		once.Do(func() {
			reads.Lock()
			defer reads.Unlock()
			if r.n--; r.n == 0 {
				delete(reads.by, k)
			}
		})
	}
}

// moved is a write to project's inboxes under state: a read begun reads the
// list again on its next ask.
func moved(state, project string) {
	reads.Lock()
	defer reads.Unlock()
	if r := reads.by[[2]string{state, project}]; r != nil {
		r.gen++
		r.loaded, r.held, r.err = false, nil, nil
	}
}

// listed is agent's held notes from the fleet's list where a read of it is
// begun and s can list it, and false where the agent is read alone.
func listed(s Store, d paths.Dirs, project, agent string) ([]Marked, bool, error) {
	l, ok := s.(Lister)
	if !ok {
		return nil, false, nil
	}
	k := [2]string{d.State, project}
	reads.Lock()
	r := reads.by[k]
	if r == nil || r.single {
		reads.Unlock()
		return nil, false, nil
	}
	if r.loaded {
		held, err := r.held[agent], r.err
		reads.Unlock()
		return held, true, err
	}
	gen := r.gen
	reads.Unlock()
	held, err := l.HeldAll(d, project)
	reads.Lock()
	defer reads.Unlock()
	if errors.Is(err, ErrNoList) {
		r.single = true
		return nil, false, nil
	}
	if r.gen == gen { // no write came while it was read: the read keeps it
		r.loaded, r.held, r.err = true, held, err
	}
	return held[agent], true, err
}

// past is held's notes after the mark past, and the last one's mark, past
// where none is later: what Store's Held answers.
func past(held []Marked, after int) ([]Note, int) {
	var out []Note
	mark := after
	for _, h := range held {
		if h.Mark <= after {
			continue
		}
		mark = h.Mark
		out = append(out, h.Note)
	}
	return out, mark
}

// readOnce is s with each agent's Held answered from its fleet's list where
// a read of the fleet is begun, and each write ending what that read kept.
type readOnce struct{ Store }

func (r readOnce) Held(d paths.Dirs, project, agent string, after int) ([]Note, int, error) {
	held, ok, err := listed(r.Store, d, project, agent)
	if !ok {
		return r.Store.Held(d, project, agent, after)
	}
	if err != nil {
		return nil, 0, err
	}
	notes, mark := past(held, after)
	return notes, mark, nil
}

func (r readOnce) Post(ctx context.Context, d paths.Dirs, project, agent string, n Note) error {
	defer moved(d.State, project)
	return r.Store.Post(ctx, d, project, agent, n)
}

func (r readOnce) Handed(d paths.Dirs, project, agent string, mark int) error {
	defer moved(d.State, project)
	return r.Store.Handed(d, project, agent, mark)
}

func (r readOnce) TakeTo(ctx context.Context, d paths.Dirs, project, agent string, mark int) error {
	defer moved(d.State, project)
	return r.Store.TakeTo(ctx, d, project, agent, mark)
}

func (r readOnce) Drop(ctx context.Context, d paths.Dirs, project, agent string, out spec.LetGo) error {
	defer moved(d.State, project)
	return r.Store.Drop(ctx, d, project, agent, out)
}

// PendingWithin is the Store's where it can hold the read, read live: it
// waits for the inbox to move.
func (r readOnce) PendingWithin(d paths.Dirs, project, agent string, wait time.Duration) (int, error) {
	if s, ok := r.Store.(interface {
		PendingWithin(paths.Dirs, string, string, time.Duration) (int, error)
	}); ok {
		return s.PendingWithin(d, project, agent, wait)
	}
	return pendingIn(r.Store, d, project, agent)
}

// NoteWithin is the Store's where it can hold a read until a note comes,
// read live.
func (r readOnce) NoteWithin(ctx context.Context, d paths.Dirs, project, agent string, after int, wait time.Duration) (int, error) {
	return noteWaiterOf(r.Store).NoteWithin(ctx, d, project, agent, after, wait)
}
