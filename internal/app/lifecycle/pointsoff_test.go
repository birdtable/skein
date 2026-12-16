package lifecycle

import (
	"context"
	"fmt"
	"sync/atomic"
	"testing"
	"time"
)

// heldRead is clonesRead whose PointsArmed says it began and then waits to be
// let go, so a test sees how many clones are being read at once.
type heldRead struct {
	clonesRead
	began   chan struct{}
	release chan struct{}
	inside  atomic.Int32
	most    atomic.Int32
}

func (h *heldRead) PointsArmed(ctx context.Context, dir string) (bool, string, error) {
	n := h.inside.Add(1)
	defer h.inside.Add(-1)
	for {
		if m := h.most.Load(); n <= m || h.most.CompareAndSwap(m, n) {
			break
		}
	}
	h.began <- struct{}{}
	<-h.release
	return h.clonesRead.PointsArmed(ctx, dir)
}

// Status reads each clone's hooks, and a roster of dozens of repos read one
// after another cost seconds. PointsOff reads eight at once, no more, and says
// the same lines in the same order.
//
// What it costs when this fails: status waits on each clone in turn, a
// second more for every fifty clones.
func TestPointsOffReadsTheClonesAtOnceInTheirOrder(t *testing.T) {
	t.Parallel()
	const n, atOnce = 40, 8
	there := map[string]bool{}
	var rows [][4]string
	for i := range n {
		main := fmt.Sprintf("/box/repo-%02d", i)
		there[main] = true
		rows = append(rows, [4]string{fmt.Sprintf("agent-%02d", i), fmt.Sprintf("acme/repo-%02d", i), main, ""})
	}
	h := &heldRead{clonesRead: clonesRead{there: there, onRef: []string{"hooks"}}, began: make(chan struct{}, n), release: make(chan struct{})}
	done := make(chan []string)
	go func() { done <- PointsOff(t.Context(), h, clones(rows...)) }()
	for range atOnce { // read one after another, the first read would never let the second begin
		select {
		case <-h.began:
		case <-time.After(10 * time.Second):
			t.Fatalf("%d clones are not read at once: only %d began", atOnce, h.most.Load())
		}
	}
	close(h.release)
	off := <-done
	if got := h.most.Load(); got != atOnce {
		t.Errorf("%d clones were read at once, want %d", got, atOnce)
	}
	if len(off) != n {
		t.Fatalf("%d lines, want %d", len(off), n)
	}
	for i, l := range off {
		if want := fmt.Sprintf("agent-%02d: acme/repo-%02d's pushes run hooks", i, i); l[:len(want)] != want {
			t.Fatalf("line %d is %q, want it to open %q", i, l, want)
		}
	}
}
