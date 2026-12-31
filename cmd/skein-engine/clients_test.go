package main

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/birdtable/skein/internal/facts/refused"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// aWrite is a write of acme's, by the name skein-database knows it by.
func aWrite() spec.DatabaseMessage { return spec.DatabaseMessage{Name: spec.DatabaseWrites()[0]} }

// wired is the client of acme's database whose writes answer answers, its
// refused writes kept under state.
func wired(t *testing.T, state string, say func(string, ...any), answer func(spec.DatabaseMessage) (spec.DatabaseAnswer, error)) *database {
	t.Helper()
	send := func(_ context.Context, m spec.DatabaseMessage) (spec.DatabaseAnswer, error) { return answer(m) }
	return newDatabase(t.Context(), wiring{name: spec.DatabaseNameOf("acme"), state: state, say: say, write: send, read: send, letGo: func() {}})
}

// A write is told before its caller is answered, a refused one too, since it
// may be there from a try whose answer was lost, and a refused one is kept to
// be shown.
//
// What it costs when this fails: a list read right after its own change lacks
// it, or nobody ever hears that a write was refused.
func TestAWriteIsToldBeforeItsCallerIsAnswered(t *testing.T) {
	t.Parallel()
	state := isolate.TempDir(t)
	synctest.Test(t, func(t *testing.T) {
		refuse := false
		db := wired(t, state, t.Logf, func(spec.DatabaseMessage) (spec.DatabaseAnswer, error) {
			if refuse {
				return spec.DatabaseAnswer{Refused: spec.RefusalOf(errors.New("no such agent"))}, nil
			}
			return spec.DatabaseAnswer{}, nil
		})
		var told atomic.Value
		db.OnWrite(func(write string, _ spec.DatabaseAnswer) { told.Store(write) })
		if a, err := db.q.Send(t.Context(), aWrite()); err != nil || a.Refused != nil {
			t.Fatalf("a write: %+v, %v", a, err)
		}
		if got := told.Swap(""); got != aWrite().Name {
			t.Errorf("told of %q as its caller was answered, want %q", got, aWrite().Name)
		}
		refuse = true
		if a, err := db.q.Send(t.Context(), aWrite()); err != nil || a.Refused == nil {
			t.Fatalf("a refused write: %+v, %v", a, err)
		}
		if got := told.Load(); got != aWrite().Name {
			t.Errorf("told of %q as the refused write's caller was answered, want %q", got, aWrite().Name)
		}
		synctest.Wait()
		if s, err := refused.Said(state, time.Now(), spec.DatabaseNameOf("acme")); err != nil || !strings.Contains(s, "no such agent") {
			t.Errorf("the refused write is shown as %q, %v", s, err)
		}
	})
}

// A restore has what was read let go, and only then are writes taken again:
// those for the restored database.
//
// What it costs when this fails: after a restore every write of the Engine is
// refused until it starts again, or one decided on rows of the old database is
// written to the restored one.
func TestARestoreIsToldAndThenWritesGoOn(t *testing.T) {
	t.Parallel()
	state := isolate.TempDir(t)
	synctest.Test(t, func(t *testing.T) {
		copyNow := "first"
		db := wired(t, state, t.Logf, func(m spec.DatabaseMessage) (spec.DatabaseAnswer, error) {
			if m.Copy != "" && m.Copy != copyNow {
				return spec.DatabaseAnswer{Copy: copyNow, Refused: spec.RefusalOf(spec.ErrDatabaseReplaced)}, nil
			}
			return spec.DatabaseAnswer{Copy: copyNow}, nil
		})
		let := make(chan struct{})
		var told atomic.Int32
		db.OnReplaced(func() { told.Add(1); <-let })
		send := func() *spec.DatabaseRefusal {
			a, err := db.q.Send(t.Context(), aWrite())
			if err != nil {
				t.Fatal(err)
			}
			return a.Refused
		}
		if _, err := db.q.Send(t.Context(), spec.DatabaseMessage{Name: "a read"}); err != nil { // what the restore makes old
			t.Fatal(err)
		}
		if r := send(); r != nil {
			t.Fatalf("a write before the restore: %+v", r)
		}
		copyNow = "restored"
		late := make(chan *spec.DatabaseRefusal, 1)
		go func() { late <- send() }()
		synctest.Wait()
		if r := send(); r == nil {
			t.Error("a write was taken while what was read before the restore is still held")
		}
		close(let)
		if r := <-late; r == nil {
			t.Error("a write decided on what was read before the restore was stored in the restored database")
		}
		synctest.Wait()
		if r := send(); r != nil || told.Load() != 1 {
			t.Errorf("a write after it was let go: %+v, told %d times, want taken and once", r, told.Load())
		}
	})
}

// A database closed while skein-database is away says how many writes wait,
// is kept, and its writes are still sent once skein-database is back.
//
// What it costs when this fails: a fleet let go while skein-database restarts
// loses the writes that waited, and nobody is told.
func TestACloseWithWritesWaitingKeepsThem(t *testing.T) {
	t.Parallel()
	state := isolate.TempDir(t)
	synctest.Test(t, func(t *testing.T) {
		var away atomic.Bool
		away.Store(true)
		var said []string
		db := wired(t, state, func(f string, a ...any) { said = append(said, fmt.Sprintf(f, a...)) }, func(spec.DatabaseMessage) (spec.DatabaseAnswer, error) {
			if away.Load() {
				return spec.DatabaseAnswer{}, spec.ErrDatabaseDown
			}
			return spec.DatabaseAnswer{}, nil
		})
		wrote := make(chan error, 1)
		go func() { _, err := db.q.Send(t.Context(), aWrite()); wrote <- err }()
		synctest.Wait()
		if err := db.Close(); err == nil || !strings.Contains(err.Error(), "1 writes are not confirmed") {
			t.Errorf("closed with a write waiting: %v", err)
		}
		if err := <-wrote; err == nil {
			t.Error("the write's caller was told it was stored")
		}
		if len(said) != 1 || !strings.HasPrefix(said[0], spec.DatabaseNameOf("acme")+": ") {
			t.Errorf("it said %q, want one line that names the database", said)
		}
		away.Store(false)
		if _, err := db.q.Send(t.Context(), aWrite()); err != nil {
			t.Fatal(err)
		}
		if err := db.Close(); err != nil {
			t.Errorf("closed with every write confirmed: %v", err)
		}
	})
}
