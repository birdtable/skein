package event

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

type batches [][]spec.SpoolEvent

func (b *batches) PutMachineEvents(_ context.Context, events []spec.SpoolEvent) error {
	*b = append(*b, events)
	return errors.New("no engine")
}

// A machine event is sent later with the others: when batchMost are held, and
// the rest at the Flush. A send that fails fails no record, and one that names
// a project is refused.
//
// What it costs when this fails: every outside call waits on the engine's
// socket, events never reach the database, or a command fails because no
// engine runs.
func TestMachineEventsAreSentInBatches(t *testing.T) {
	t.Parallel()
	var sent batches
	b := &Batch{To: &sent}
	for range batchMost + 2 {
		if err := b.Add(t.Context(), Event{Kind: "skein.edge", Src: "edges"}); err != nil {
			t.Fatal(err)
		}
	}
	if len(sent) != 1 || len(sent[0]) != batchMost {
		t.Fatalf("before the flush %d requests were sent, want one of %d", len(sent), batchMost)
	}
	b.Flush(t.Context())
	b.Flush(t.Context())
	if len(sent) != 2 || len(sent[1]) != 2 {
		t.Fatalf("after the flushes %d requests were sent, want a second of the 2 left", len(sent))
	}
	if err := b.Add(t.Context(), Event{Project: "acme", Kind: "skein.edge", Src: "edges"}); err == nil {
		t.Error("an event of a project was taken as the machine's")
	}
}

// gated says on started that a send is under way, and holds it until release.
type gated struct {
	batches
	started, release chan struct{}
}

func (g *gated) PutMachineEvents(ctx context.Context, events []spec.SpoolEvent) error {
	g.started <- struct{}{}
	<-g.release
	return g.batches.PutMachineEvents(ctx, events)
}

// An event with no other after it is sent by the timer, and a Flush that
// comes while that send runs returns once it has ended.
//
// What it costs when this fails: a long-running command keeps its record to
// itself until it ends, or one that ends as the timer sends loses it.
func TestAHeldEventIsSentByTheTimer(t *testing.T) {
	t.Parallel()
	sent := &gated{started: make(chan struct{}, 1), release: make(chan struct{})}
	b := &Batch{To: sent, every: time.Millisecond}
	if err := b.Add(t.Context(), Event{Kind: "skein.edge", Src: "edges"}); err != nil {
		t.Fatal(err)
	}
	select {
	case <-sent.started:
	case <-time.After(10 * time.Second):
		t.Fatal("the timer sent nothing")
	}
	flushed := make(chan struct{})
	go func() {
		b.Flush(t.Context())
		close(flushed)
	}()
	select {
	case <-flushed:
		t.Error("the flush returned while the timer's send ran")
	case <-time.After(50 * time.Millisecond):
	}
	close(sent.release)
	<-flushed
	if len(sent.batches) != 1 {
		t.Errorf("%d requests were sent, want 1", len(sent.batches))
	}
}
