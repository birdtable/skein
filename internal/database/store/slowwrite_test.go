//go:build cgo

package store

import (
	"context"
	"database/sql"
	"strings"
	"testing"
	"time"
)

// A transaction that holds the writer past SlowWrite is told, naming the
// store function that queued it and how long it took; a quick one is not.
//
// What it costs when this fails: a request that waits seconds behind the
// writer leaves nothing in the Engine's log to say what held it.
func TestAWriteThatHoldsTheWriterLongIsToldByWhoQueuedIt(t *testing.T) {
	t.Parallel()
	w, err := OpenWriter(t.Context(), "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = w.Close() })
	told := make(chan string, 4)
	w.TellSlow(func(what string, took time.Duration) { told <- what + " " + took.String() })
	if err := w.queue(t.Context(), func(context.Context, *sql.Tx) error { return nil }); err != nil {
		t.Fatal(err)
	}
	long := func(ctx context.Context, _ *sql.Tx) error {
		select {
		case <-time.After(SlowWrite + 50*time.Millisecond):
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	if err := w.queue(t.Context(), long); err != nil {
		t.Fatal(err)
	}
	select {
	case got := <-told:
		if !strings.HasPrefix(got, "store.TestAWriteThatHoldsTheWriterLongIsToldByWhoQueuedIt ") {
			t.Errorf("the slow write was told as %q, want it named by the test that queued it", got)
		}
	default:
		t.Fatal("a write that held the writer past SlowWrite was not told")
	}
	if len(told) != 0 {
		t.Errorf("more was told: %q", <-told)
	}
}
