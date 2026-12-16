package lifecycle

import (
	"context"
	"fmt"
	"testing"
	"time"
)

// slowRead is clonesRead whose every git read takes a while, as a cold
// clone's does.
type slowRead struct {
	clonesRead
	wait time.Duration
}

func (s slowRead) PointsArmed(ctx context.Context, dir string) (bool, string, error) {
	time.Sleep(s.wait)
	return s.clonesRead.PointsArmed(ctx, dir)
}

// Status reads each clone's hooks, and a roster of dozens of repos read one
// after another cost seconds. PointsOff reads them at once, and says the same lines in
// the same order.
//
// What it costs when this fails: status waits on each clone in turn, a
// second more for every fifty clones.
func TestPointsOffReadsTheClonesAtOnceInTheirOrder(t *testing.T) { //nolint:paralleltest // it times a wall clock, which other tests' load would move
	const n, wait = 40, 20 * time.Millisecond
	there := map[string]bool{}
	var rows [][4]string
	for i := range n {
		main := fmt.Sprintf("/box/repo-%02d", i)
		there[main] = true
		rows = append(rows, [4]string{fmt.Sprintf("agent-%02d", i), fmt.Sprintf("acme/repo-%02d", i), main, ""})
	}
	r := slowRead{clonesRead{there: there, onRef: []string{"hooks"}}, wait}
	began := time.Now()
	off := PointsOff(t.Context(), r, clones(rows...))
	took := time.Since(began)
	if len(off) != n {
		t.Fatalf("%d lines, want %d", len(off), n)
	}
	for i, l := range off {
		if want := fmt.Sprintf("agent-%02d: acme/repo-%02d's pushes run hooks", i, i); l[:len(want)] != want {
			t.Fatalf("line %d is %q, want it to open %q", i, l, want)
		}
	}
	if limit := n * wait / 3; took > limit {
		t.Errorf("%d clones took %s, over %s: they are read one after another", n, took, limit)
	}
}
