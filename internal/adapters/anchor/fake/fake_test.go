package fake

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/spec/contract"
)

func heads() (first, second spec.Head) {
	return spec.Head{Seq: 7, Hash: "aa"}, spec.Head{Seq: 8, Hash: "bb"}
}

// The fake passes the Anchor contract suite.
//
// What it costs when this fails: every test that anchors through the fake
// rests on a sink the contract refuses, and a green there proves nothing.
func TestFakeKeepsTheAnchorContract(t *testing.T) {
	t.Parallel()
	contract.Anchor(t, func(t *testing.T) contract.AnchorCase {
		t.Helper()
		return contract.AnchorCase{Anchor: New()}
	})
}

// What it costs when this fails: the acceptance suite cannot say which heads
// the engine asked an anchor to hold.
func TestFakeRecordsEveryHead(t *testing.T) {
	t.Parallel()
	h1, h2 := heads()
	a := New()
	want := []spec.Head{h1, h2, h1}
	for _, h := range want {
		if _, err := a.Anchor(t.Context(), h); err != nil {
			t.Fatal(err)
		}
	}
	got := a.Held()
	if len(got) != len(want) {
		t.Fatalf("held %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("held[%d] = %v, want %v", i, got[i], want[i])
		}
	}
}

// What it costs when this fails: a test that sets Fail sees a receipt, and an
// engine's anchor-down path is never run.
func TestFakeFailsAndHoldsNothing(t *testing.T) {
	t.Parallel()
	h1, _ := heads()
	boom := errors.New("anchor down")
	a := New()
	a.Fail = boom
	if _, err := a.Anchor(t.Context(), h1); !errors.Is(err, boom) {
		t.Fatalf("err = %v, want %v", err, boom)
	}
	if n := len(a.Held()); n != 0 {
		t.Errorf("a failed call held %d heads", n)
	}
}

// What it costs when this fails: the engine's time-out path is tested against
// an anchor that answers at once.
func TestFakeTimesOut(t *testing.T) {
	t.Parallel()
	h1, _ := heads()
	a := New()
	a.TimeOut = true
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Millisecond)
	defer cancel()
	if _, err := a.Anchor(ctx, h1); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v, want the deadline", err)
	}
	if n := len(a.Held()); n != 0 {
		t.Errorf("a timed-out call held %d heads", n)
	}
}

// What it costs when this fails: a receipt that names another head passes as
// the proof of the one asked for, and the engine trusts an anchor that lied.
func TestFakeLiesAndVerifyRefusesIt(t *testing.T) {
	t.Parallel()
	h1, _ := heads()
	a := New()
	a.Lie = true
	r, err := a.Anchor(t.Context(), h1)
	if err != nil {
		t.Fatal(err)
	}
	if r.Head == h1 {
		t.Fatalf("the lying receipt names the head asked for: %+v", r)
	}
	if err := a.Verify(t.Context(), h1, r); err == nil {
		t.Error("Verify passed a receipt that names another head")
	}
}
