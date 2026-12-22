//go:build cgo

package store

import (
	"database/sql"
	"errors"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// The Host's rows hold as the record has them. A timer is put over the row
// of its key, read back by machine the first due first, and dropped, a
// timer not there dropping with no error; one of a kind the record does
// not know is refused. Each put and drop is told as a move of host_timers,
// before its caller is answered. A message's row is found by its id: a repeat sets
// its delivery and never clears it, and what it left unread is NULL.
//
// What it costs when this fails: a retry set twice fires twice, a timer of
// another machine fires here, a timer set while the Host's clock sleeps
// fires late, or a delivered message reads as held.
func TestTheHostsRowsHoldAsTheRecordHasThem(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	w, err := OpenFleetWriter(ctx, paths.Dirs{State: isolate.TempDir(t)}, "acme")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = w.Close() })
	at := time.Date(2026, 12, 7, 9, 0, 0, 0, time.UTC)
	var told atomic.Int64
	w.Announce(func(moved []spec.Moved) {
		if slices.Contains(moved, spec.Moved{Table: spec.MovedHostTimers}) {
			told.Add(1)
		}
	})
	moves := func(what string, want int64) {
		t.Helper()
		if n := told.Swap(0); n != want {
			t.Errorf("%s was told as %d moves of host_timers, want %d", what, n, want)
		}
	}

	retry := spec.HostTimer{Project: "acme", Machine: "box", Agent: "builder-2", Kind: spec.TimerDeliverRetry, Ref: "m1", FiresAt: at.Add(time.Minute), SetAt: at}
	for _, tm := range []spec.HostTimer{
		retry,
		{Project: "acme", Machine: "box", Agent: "hub", Kind: spec.TimerWake, FiresAt: at.Add(30 * time.Second), SetAt: at},
		{Project: "acme", Machine: "other", Agent: "lead", Kind: spec.TimerWake, FiresAt: at, SetAt: at},
	} {
		if err := w.PutHostTimer(ctx, tm); err != nil {
			t.Fatalf("put %+v: %v", tm, err)
		}
	}
	moves("three timers put", 3)
	retry.Attempts, retry.FiresAt = 1, at.Add(2*time.Minute)
	if err := w.PutHostTimer(ctx, retry); err != nil {
		t.Fatal(err)
	}
	got, err := w.HostTimers(ctx, "acme", "box")
	if err != nil || len(got) != 2 || got[0].Agent != "hub" || got[1] != retry {
		t.Fatalf("box's timers: %+v, %v; want hub's wake, then %+v", got, err, retry)
	}
	if err := w.DropHostTimer(ctx, "acme", "box", "builder-2", spec.TimerDeliverRetry, "m1"); err != nil {
		t.Fatal(err)
	}
	moves("a timer put again and dropped", 2)
	if err := w.DropHostTimer(ctx, "acme", "box", "builder-2", spec.TimerDeliverRetry, "m1"); err != nil {
		t.Errorf("dropping a timer that is not there: %v", err)
	}
	if got, err := w.HostTimers(ctx, "acme", "box"); err != nil || len(got) != 1 || got[0].Agent != "hub" {
		t.Errorf("after the drop: %+v, %v", got, err)
	}
	if err := w.PutHostTimer(ctx, spec.HostTimer{Project: "acme", Machine: "box", Agent: "hub", Kind: "nap", FiresAt: at, SetAt: at}); !errors.Is(err, spec.ErrRefusedRow) {
		t.Errorf("a kind the record does not know: %v", err)
	}

	m := spec.HostMessage{ID: "m1", Project: "acme", Machine: "box", From: "hub", To: "hub-2", Text: "hello", At: at, Held: "hub-2 is parked: its next start delivers it"}
	if err := w.PutMessage(ctx, m); err != nil {
		t.Fatal(err)
	}
	row := func() (session sql.NullString, delivered sql.NullTime, held bool, thread sql.NullString, bytes int) {
		t.Helper()
		if err := w.s.db.QueryRowContext(ctx, `SELECT to_session_id, delivered_at, held, thread, bytes FROM messages WHERE action_id = 'm1'`).
			Scan(&session, &delivered, &held, &thread, &bytes); err != nil {
			t.Fatal(err)
		}
		return
	}
	if s, d, h, th, b := row(); s.Valid || d.Valid || !h || th.Valid || b != 5 {
		t.Errorf("the held message's row: session %v, delivered %v, held %v, thread %v, bytes %d", s, d, h, th, b)
	}
	m.Held, m.Delivered, m.Session = "", at.Add(time.Hour), "s-2"
	if err := w.PutMessage(ctx, m); err != nil {
		t.Fatal(err)
	}
	m.Held, m.Delivered, m.Session = "asked again", time.Time{}, ""
	if err := w.PutMessage(ctx, m); err != nil {
		t.Fatal(err)
	}
	if s, d, h, _, _ := row(); s.String != "s-2" || !d.Time.Equal(at.Add(time.Hour)) || h {
		t.Errorf("a repeat cleared the delivery: session %v, delivered %v, held %v", s, d, h)
	}
	if err := w.PutMessage(ctx, spec.HostMessage{ID: "m2", Project: "acme", At: at}); !errors.Is(err, spec.ErrRefusedRow) {
		t.Errorf("a message to nobody: %v", err)
	}
}
