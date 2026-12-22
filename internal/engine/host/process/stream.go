package process

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// keepMoved is how many of the latest commits the stream keeps: a reader
// whose cursor is within them resumes where it was, and one further back
// is told to read each fleet again.
const keepMoved = 1024

// errStreamStopped is a Follow after the engine has begun to stop.
var errStreamStopped = errors.New("skein-engine is stopping, so its commits can't be followed")

// stream is the engine's commits as spec.EngineStream has them: each owned
// fleet's writer tells it the tables a commit moved (store's Announce),
// each becomes the next Moved, and every reader following is handed it.
// owned is the fleets owned now, for a reader that must read them again;
// it is never called with mu held, so a let-go that holds the fleets'
// lock while its writer commits never waits on a reader.
type stream struct {
	run   string
	owned func() []string

	mu      sync.Mutex
	seq     int64
	kept    []spec.Moved // the latest keepMoved, oldest first
	readers map[*reader]struct{}
	done    chan struct{}
	stopped bool
}

// A reader is one Follow's commits not yet taken, one per fleet, table,
// agent and what, the latest, and its wake, set when one is added.
type reader struct {
	pending map[foldKey]spec.Moved
	wake    chan struct{}
}

// foldKey is what a reader's commits not yet taken fold by.
type foldKey struct{ project, table, agent, what string }

func keyOf(m spec.Moved) foldKey { return foldKey{m.Project, m.Table, m.Agent, m.What} }

// newStream is a stream with nothing committed yet, its run a name of its
// own, so a cursor from another process is never resumed.
func newStream(owned func() []string) *stream {
	b := make([]byte, 8)
	_, _ = rand.Read(b) // crypto/rand.Read does not fail
	return &stream{run: hex.EncodeToString(b), owned: owned, readers: map[*reader]struct{}{}, done: make(chan struct{})}
}

func (r *reader) add(m spec.Moved) {
	if had := r.pending[keyOf(m)]; had.At.After(m.At) {
		m.At, m.Source = had.At, had.Source // m's event was taken in late
	}
	r.pending[keyOf(m)] = m
	select {
	case r.wake <- struct{}{}:
	default:
	}
}

// moved is a commit of project's and what it moved, as Announce tells it:
// each the next Moved, kept and handed to every reader. It never
// waits on a reader.
func (s *stream) moved(project string, moved []spec.Moved) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.stopped {
		return
	}
	for _, t := range moved {
		s.seq++
		m := t
		m.Project, m.Cursor = project, spec.StreamCursor{Run: s.run, Seq: s.seq}
		if len(s.kept) == keepMoved {
			s.kept = slices.Delete(s.kept, 0, 1)
		}
		s.kept = append(s.kept, m)
		for r := range s.readers {
			r.add(m)
		}
	}
}

// Follow is spec.EngineStream's: the commits after after, from the kept
// ones where after is this run's and within them, else one Moved of Table
// "" for each fleet owned, and then each commit as it comes. The zero
// cursor starts from now.
func (s *stream) Follow(ctx context.Context, after spec.StreamCursor) (<-chan spec.Moved, error) {
	owned := s.owned() // before mu: see stream
	s.mu.Lock()
	if s.stopped {
		s.mu.Unlock()
		return nil, errStreamStopped
	}
	r := &reader{pending: map[foldKey]spec.Moved{}, wake: make(chan struct{}, 1)}
	switch {
	case after == spec.StreamCursor{}:
	case after.Run == s.run && after.Seq <= s.seq && after.Seq >= s.seq-int64(len(s.kept)):
		for _, m := range s.kept {
			if m.Cursor.Seq > after.Seq {
				r.add(m)
			}
		}
	default:
		now := spec.StreamCursor{Run: s.run, Seq: s.seq}
		for _, p := range owned {
			r.add(spec.Moved{Project: p, Cursor: now})
		}
	}
	s.readers[r] = struct{}{}
	s.mu.Unlock()
	out := make(chan spec.Moved)
	go s.pump(ctx, r, out)
	return out, nil
}

// pump hands r's commits to out, in order, until ctx ends or the stream
// stops, and then closes out.
func (s *stream) pump(ctx context.Context, r *reader, out chan<- spec.Moved) {
	defer close(out)
	defer s.drop(r)
	for {
		for m, ok := s.take(r); ok; m, ok = s.take(r) {
			select {
			case out <- m:
			case <-ctx.Done():
				return
			case <-s.done:
				return
			}
		}
		select {
		case <-r.wake:
		case <-ctx.Done():
			return
		case <-s.done:
			return
		}
	}
}

// take is the first of r's commits not yet taken, taken: one at a time,
// so what r has not taken stays folded while it is sent the one before.
func (s *stream) take(r *reader) (spec.Moved, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var first spec.Moved
	found := false
	for _, m := range r.pending {
		if !found || before(m, first) {
			first, found = m, true
		}
	}
	if found {
		delete(r.pending, keyOf(first))
	}
	return first, found
}

// before is whether a comes before b in a reader's stream: by its place,
// and among those read again at one place, by fleet and table.
func before(a, b spec.Moved) bool {
	if a.Cursor.Seq != b.Cursor.Seq {
		return a.Cursor.Seq < b.Cursor.Seq
	}
	ka, kb := keyOf(a), keyOf(b)
	return cmp.Or(strings.Compare(ka.project, kb.project), strings.Compare(ka.table, kb.table),
		strings.Compare(ka.agent, kb.agent), strings.Compare(ka.what, kb.what)) < 0
}

func (s *stream) drop(r *reader) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.readers, r)
}

// stop ends every reader's channel and refuses a Follow after it.
func (s *stream) stop() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.stopped {
		s.stopped = true
		close(s.done)
	}
}

// An announcer is a fleet's database whose writer tells which tables each
// commit moved: the store's Writer.
type announcer interface {
	Announce(tell func(moved []spec.Moved))
}

// slowTeller is a fleet's database that says the transactions that held its
// writer long (store.Writer.TellSlow).
type slowTeller interface {
	TellSlow(tell func(what string, took time.Duration))
}

var _ spec.EngineStream = (*Fleets)(nil)

// Follow is spec.EngineStream's, over the owned fleets' commits.
func (f *Fleets) Follow(ctx context.Context, after spec.StreamCursor) (<-chan spec.Moved, error) {
	return f.stream.Follow(ctx, after)
}

// ReadingStale puts a read's finding that project's reading is stale on the
// stream, which the fleet's worker runs a round for.
func (f *Fleets) ReadingStale(project string) {
	f.stream.moved(project, []spec.Moved{{Table: spec.MovedReading}})
}

// ownedNames is the fleets owned now, by name.
func (f *Fleets) ownedNames() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	names := make([]string, 0, len(f.owned))
	for name := range f.owned {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}
