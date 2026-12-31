package socket

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// keepMoved is how many of the latest commits the stream keeps: a reader
// whose cursor is within them resumes where it was, and one further back
// is told to read each fleet again.
const keepMoved = 1024

// A Stream is one program's commits as spec.CommitStream has them: each
// open database's writer tells it the tables a commit moved (the store's
// Announce), each becomes the next Moved, and every reader following is
// handed it. projects are the fleets a reader must read again; it is never
// called with mu held, so a caller that holds its own lock while a writer
// commits never waits on a reader.
type Stream struct {
	run      string
	program  string
	projects func() []string

	mu      sync.Mutex
	seq     int64
	kept    []spec.Moved // the latest keepMoved, oldest first
	readers map[*reader]struct{}
	done    chan struct{}
	stopped bool
}

var _ spec.CommitStream = (*Stream)(nil)

// A reader is one Follow's commits not yet taken, one per fleet, table,
// agent and what, the latest, and its wake, set when one is added.
type reader struct {
	pending map[foldKey]spec.Moved
	wake    chan struct{}
}

// foldKey is what a reader's commits not yet taken fold by.
type foldKey struct{ project, table, agent, what string }

func keyOf(m spec.Moved) foldKey { return foldKey{m.Project, m.Table, m.Agent, m.What} }

// NewStream is program's stream with nothing committed yet, its run a name
// of its own, so a cursor from another process is never resumed.
func NewStream(program string, projects func() []string) *Stream {
	b := make([]byte, 8)
	_, _ = rand.Read(b) // crypto/rand.Read does not fail
	return &Stream{run: hex.EncodeToString(b), program: program, projects: projects, readers: map[*reader]struct{}{}, done: make(chan struct{})}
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

// Moved is a commit of project's and what it moved, as Announce tells it:
// each the next Moved, kept and handed to every reader. It never
// waits on a reader.
func (s *Stream) Moved(project string, moved []spec.Moved) {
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
// "" for each of the fleets, and then each commit as it comes. The zero
// cursor starts from now.
func (s *Stream) Follow(ctx context.Context, after spec.StreamCursor) (<-chan spec.Moved, error) {
	projects := s.projects() // before mu: see Stream
	s.mu.Lock()
	if s.stopped {
		s.mu.Unlock()
		return nil, fmt.Errorf("%s is stopping, so its commits can't be followed", s.program)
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
		for _, p := range projects {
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
func (s *Stream) pump(ctx context.Context, r *reader, out chan<- spec.Moved) {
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
func (s *Stream) take(r *reader) (spec.Moved, bool) {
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

func (s *Stream) drop(r *reader) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.readers, r)
}

// Stop ends every reader's channel and refuses a Follow after it.
func (s *Stream) Stop() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.stopped {
		s.stopped = true
		close(s.done)
	}
}

// Streams serves s as JSON lines: first spec.DatabaseStreamOpen, then a
// spec.Moved for each commit after the cursor ?run= and ?seq= name (none is
// from now), each line sent as it is written, until the caller hangs up or
// the stream stops. A cursor it can't read is refused (400), and a stream
// that can't be followed, as while the program stops, is 503.
func Streams(s spec.EngineStream) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		after, err := cursorOf(r)
		if err != nil {
			say(w, http.StatusBadRequest, spec.DatabaseProgramRefusal{Error: err.Error()})
			return
		}
		moved, err := s.Follow(r.Context(), after)
		if err != nil {
			say(w, http.StatusServiceUnavailable, spec.DatabaseProgramRefusal{Error: err.Error()})
			return
		}
		w.Header().Set("Content-Type", "application/x-ndjson")
		w.WriteHeader(http.StatusOK)
		enc, flush := json.NewEncoder(w), http.NewResponseController(w)
		if enc.Encode(spec.DatabaseStreamOpen{Version: spec.DatabaseMessagesVersion}) != nil || flush.Flush() != nil {
			return
		}
		for m := range moved {
			if enc.Encode(m) != nil || flush.Flush() != nil {
				return // the caller hung up: r's context ends, and with it moved
			}
		}
	})
}

// cursorOf is the cursor r's query names: run and seq both, or neither.
func cursorOf(r *http.Request) (spec.StreamCursor, error) {
	q := r.URL.Query()
	run, seq := q.Get("run"), q.Get("seq")
	if run == "" && seq == "" {
		return spec.StreamCursor{}, nil
	}
	n, err := strconv.ParseInt(seq, 10, 64)
	if run == "" || err != nil || n < 0 {
		return spec.StreamCursor{}, fmt.Errorf("a stream's cursor is a run and a count of 0 or more: got run %q and seq %q", run, seq)
	}
	return spec.StreamCursor{Run: run, Seq: n}, nil
}
