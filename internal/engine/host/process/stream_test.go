package process

import (
	"context"
	"slices"
	"sync"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// toldStream tells every follower each commit as it comes, with no cursor,
// no fold and no stop: what a keeper's own waits need of a stream.
type toldStream struct {
	mu        sync.Mutex
	followers []chan spec.Moved
}

func (s *toldStream) Moved(project string, moved []spec.Moved) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, m := range moved {
		m.Project = project
		for _, f := range s.followers {
			f <- m
		}
	}
}

func (s *toldStream) Follow(ctx context.Context, _ spec.StreamCursor) (<-chan spec.Moved, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	f := make(chan spec.Moved, 64)
	s.followers = append(s.followers, f)
	context.AfterFunc(ctx, func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.followers = slices.DeleteFunc(s.followers, func(c chan spec.Moved) bool { return c == f })
		close(f)
	})
	return f, nil
}

func (s *toldStream) Stop() {}

// A stale reading is a move on the stream, naming its fleet.
//
// What it costs when this fails: the fleet's worker never hears that a read
// found its reading stale.
func TestAStaleReadingIsAMoveOnTheStream(t *testing.T) {
	t.Parallel()
	f := &Fleets{stream: &toldStream{}}
	moved, err := f.Follow(t.Context(), spec.StreamCursor{})
	if err != nil {
		t.Fatal(err)
	}
	f.ReadingStale("acme")
	got := []spec.Moved{<-moved}
	if want := []spec.Moved{{Project: "acme", Table: spec.MovedReading}}; !slices.Equal(got, want) {
		t.Errorf("the move is %+v", got)
	}
}
