package edges

import (
	"errors"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/facts/event"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// stubLocker gives a lock, or err; its Held counts its releases.
type stubLocker struct {
	err      error
	released *int
}

type stubHeld struct{ released *int }

func (s stubLocker) Lock(string, time.Duration) (spec.Held, error) {
	if s.err != nil {
		return nil, s.err
	}
	return stubHeld{released: s.released}, nil
}

func (h stubHeld) Release() error { *h.released++; return nil }

// The wrapped lock answers as the unwrapped one, its Release reaches the
// inner Held, and each lock and release is one edge event on the lock's
// path, redacted as the recorder redacts a path; a lock another holds is a refused call with its reason.
func TestWrapLocker(t *testing.T) {
	t.Parallel()
	var got []event.Event
	r := &Recorder{Append: func(e event.Event) error { got = append(got, e); return nil }}
	released := 0
	h, err := WrapLocker(stubLocker{released: &released}, r).Lock("/s/room.lock", time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if err := h.Release(); err != nil || released != 1 {
		t.Fatalf("release: %v, %d inner releases, want 1", err, released)
	}
	if _, err := WrapLocker(stubLocker{err: spec.ErrBusy}, r).Lock("/s/room.lock", 0); !errors.Is(err, spec.ErrBusy) {
		t.Fatalf("a busy lock answered %v, want spec.ErrBusy", err)
	}
	ops := []string{"lock", "unlock", "lock"}
	if len(got) != len(ops) {
		t.Fatalf("%d events, want %d", len(got), len(ops))
	}
	target := edgeOf(t, got[0]).Target
	for i, op := range ops {
		e := edgeOf(t, got[i])
		if e.Adapter != "machine" || e.Op != op || e.Target == "" || e.Target != target || e.Target == "/s/room.lock" {
			t.Errorf("event %d: %+v, want machine %s on the lock's path, redacted as every other's", i, e, op)
		}
	}
	if e := edgeOf(t, got[2]); e.Outcome == spec.OutcomeOK {
		t.Errorf("a busy lock was recorded ok: %+v", e)
	}
}
