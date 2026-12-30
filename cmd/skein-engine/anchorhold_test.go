//go:build cgo

package main

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/database/store"
	"github.com/birdtable/skein/internal/engine/orchestrator/anchoring"
	"github.com/birdtable/skein/internal/facts/ledger"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// stuck is an anchor whose send says it is out, and fails once it is told
// to.
type stuck struct{ out, fail chan struct{} }

func (s stuck) Anchor(ctx context.Context, _ spec.Head) (spec.Receipt, error) {
	close(s.out)
	select {
	case <-s.fail:
		return spec.Receipt{}, errors.New("the service is down")
	case <-ctx.Done():
		return spec.Receipt{}, ctx.Err()
	}
}

func (stuck) Verify(context.Context, spec.Head, spec.Receipt) error { return nil }

// nextLine appends a line of acme's on machine box to w, sealed onto its
// head, and returns the new head.
func nextLine(ctx context.Context, t *testing.T, w *store.Writer) spec.Head {
	t.Helper()
	head, err := w.Head(ctx, "box")
	if err != nil {
		t.Fatal(err)
	}
	b, err := ledger.Next(head, ledger.Line{Machine: "box", At: time.Date(2026, 12, 7, 9, 0, 0, 0, time.UTC),
		Project: "acme", Agent: "builder-2", Action: "stop", Reason: "on the roster"})
	if err != nil {
		t.Fatal(err)
	}
	next, err := w.Append(ctx, b)
	if err != nil {
		t.Fatalf("the line after %d: %v", head.Seq, err)
	}
	return next
}

// An anchor that does not answer holds no line of the chain back: the
// writer takes the next line while the send is out, and the send that then
// fails is a gap over the head it was asked for.
//
// What it costs when this fails: a slow or dead time stamp service stops
// the fleet's ledger.
func TestAnAnchorOutHoldsNoChainLine(t *testing.T) {
	t.Parallel()
	w, err := store.OpenWriter(t.Context(), "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := w.Close(); err != nil {
			t.Error(err)
		}
	})
	nextLine(t.Context(), t, w)
	asked := nextLine(t.Context(), t, w)
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	anchor := stuck{out: make(chan struct{}), fail: make(chan struct{})}
	round := anchoring.Round{
		Machine: "box", Anchor: anchor, Kind: "tsa", Every: time.Hour, Record: w,
		Now: func() time.Time { return time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC) },
	}
	done := make(chan error, 1)
	go func() { done <- round.Run(ctx) }()
	select {
	case <-anchor.out:
	case err := <-done:
		t.Fatalf("the round ended without a send: %v", err)
	}
	next := nextLine(ctx, t, w) // while the send is out
	close(anchor.fail)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	state, err := w.AnchorState(ctx, "box")
	if err != nil {
		t.Fatal(err)
	}
	if state.Head != next || state.Last == nil || state.Last.Head != asked || state.Last.Reason != "the service is down" {
		t.Errorf("head %+v, newest row %+v; want the head at line 3 and a gap over line 2", state.Head, state.Last)
	}
}
