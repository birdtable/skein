package transcript

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/birdtable/skein/internal/kernel/fact"
)

// store is a Store that holds nothing to resume from, keeps each note's
// span, and says a file was refused when the test sets refused.
type store struct {
	mu      sync.Mutex
	notes   [][2]int64
	refused bool
	// resumeErr is a read of the index that fails
	resumeErr error
}

func (s *store) Resume(context.Context, fact.FileID) (fact.Held, bool, error) {
	return fact.Held{}, false, s.resumeErr
}

func (s *store) Note(_ fact.FileID, _ string, from, to int64, _ []byte, _ fact.Facts) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.notes = append(s.notes, [2]int64{from, to})
}

func (s *store) Refused(fact.FileID) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	r := s.refused
	s.refused = false
	return r
}

// A file whose note the store refused is read again from where the
// store holds it on the cache's next read, and noted from there at once,
// whether or not it grew; a file never refused is read on from its end.
//
// What it costs when this fails: one refused note leaves the index stale
// for that transcript for as long as the view runs, and every later note
// is refused.
func TestACacheReadsARefusedFileAgainFromTheStore(t *testing.T) {
	line := []byte(`{"type":"user","timestamp":"2026-10-21T12:00:00Z","message":{"role":"user","content":"x"}}` + "\n")
	path := written(t, line)
	s := &store{}
	c := NewCache().WithStore(s)
	if _, err := c.Read(path); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Read(path); err != nil || c.Parsed() != int64(len(line)) {
		t.Fatalf("a file read twice unchanged parsed %d bytes: %v", c.Parsed(), err)
	}
	s.refused = true
	if _, err := c.Read(path); err != nil {
		t.Fatal(err)
	}
	if c.Parsed() != 2*int64(len(line)) {
		t.Errorf("after a refusal the cache parsed %d bytes, want the file again", c.Parsed())
	}
	want := [][2]int64{{0, int64(len(line))}, {0, int64(len(line))}}
	if len(s.notes) != 2 || s.notes[0] != want[0] || s.notes[1] != want[1] {
		t.Errorf("noted %v, want %v", s.notes, want)
	}
}

// The transcript cache passes a failed index read up and
// never takes it for nothing held: Read returns the read's error and
// parses nothing, so the transcript is unread, not read again from offset
// 0; with the read whole again, it is read.
//
// What it costs when this fails: an index read that times out parses a
// 700 MB transcript from its first byte, in the view's answer.
func TestEveryFeederPassesAResumeErrorUp(t *testing.T) {
	path := written(t, []byte(`{"type":"user","timestamp":"2026-10-21T12:00:00Z","message":{"role":"user","content":"x"}}`+"\n"))
	failed := errors.New("context deadline exceeded")
	s := &store{resumeErr: failed}
	c := NewCache().WithStore(s)
	if f, err := c.Read(path); !errors.Is(err, failed) || f != nil || c.Parsed() != 0 {
		t.Errorf("a read over a failed index read: %v, %v, %d bytes parsed; want the read's error and none", f, err, c.Parsed())
	}
	s.resumeErr = nil
	if f, err := c.Read(path); err != nil || f == nil || c.Parsed() == 0 {
		t.Errorf("the read whole again: %v, %v, %d bytes", f, err, c.Parsed())
	}
}
