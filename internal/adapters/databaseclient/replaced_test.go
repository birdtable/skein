package databaseclient_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/birdtable/skein/internal/adapters/databaseclient"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// copies is skein-database as a client sees it: one database whose copy a
// restore replaces, refusing what was meant for another.
type copies struct {
	open   string
	lost   bool // its answers don't arrive
	stored []string
}

func (c *copies) send(_ context.Context, m spec.DatabaseMessage) (spec.DatabaseAnswer, error) {
	a := spec.DatabaseAnswer{Copy: c.open}
	if slices.Contains(spec.DatabaseWrites(), m.Name) {
		if m.Copy != c.open {
			a.Refused = spec.RefusalOf(spec.ErrDatabaseReplaced)
		} else if row := fmt.Sprintf("%s %d", c.open, m.Number); !slices.Contains(c.stored, row) {
			c.stored = append(c.stored, row)
		}
	}
	if c.lost {
		return spec.DatabaseAnswer{}, databaseclient.ErrNoAnswer
	}
	return a, nil
}

// A write stored and never answered is not stored again in the database a
// restore put in its place: no word of the restore is needed for it. From the
// first answer of the new copy until Reopen nothing is read or written, so
// what is decided is not decided on what was read before; then the write is
// set aside, to be shown, and the queue goes on.
//
// What it costs when this fails: a write of after the backup is in the
// restored database, or an approval read before a restore is used after it.
func TestAWriteOfBeforeARestoreIsSetAsideAndNothingIsAnsweredUntilReopen(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		base := &copies{open: "first"}
		q := databaseclient.NewQueue(base.send, 5)
		told := 0
		q.OnReplaced = func() { told++ }
		ctx, stop := context.WithCancel(t.Context())
		defer stop()
		go q.Run(ctx)
		send := func(ctx context.Context, name string, n uint64) error {
			a, err := q.Send(ctx, spec.DatabaseMessage{Name: name, Run: "run", Number: n})
			if err == nil && a.Refused != nil {
				return a.Refused
			}
			return err
		}
		if err := send(ctx, "PutProject", 1); err != nil {
			t.Fatalf("the first write, made before any answer named the copy: %v", err)
		}
		q.Reopen() // nothing was replaced
		if err := send(ctx, "PutProject", 2); err != nil {
			t.Fatal(err)
		}

		base.lost = true
		waited := make(chan error, 1)
		go func() { waited <- send(ctx, "PutProject", 3) }()
		if err := <-waited; !errors.Is(err, databaseclient.ErrNoAnswer) {
			t.Fatalf("a write whose answer is lost: %v", err)
		}
		base.open, base.lost = "second", false
		if err := send(ctx, "Jobs", 0); !errors.Is(err, spec.ErrDatabaseReplaced) {
			t.Errorf("a read of the restored database: %v, want it refused until all is read again", err)
		}
		if err := send(ctx, "PutProject", 4); !errors.Is(err, spec.ErrDatabaseReplaced) {
			t.Errorf("a write decided before all is read again: %v", err)
		}
		synctest.Wait()
		if told != 1 || q.Waiting() != 1 || len(q.SetAside()) != 0 {
			t.Fatalf("told %d times, %d waiting, set aside %+v", told, q.Waiting(), q.SetAside())
		}

		q.Reopen()
		if aside := q.SetAside(); len(aside) != 1 || aside[0].Message.Number != 3 || aside[0].Why == "" || q.Waiting() != 0 {
			t.Errorf("set aside %+v, %d waiting, want the write of before the restore", aside, q.Waiting())
		}
		if err := errors.Join(send(ctx, "Jobs", 0), send(ctx, "PutProject", 5)); err != nil {
			t.Errorf("once all is read again: %v", err)
		}
		if want := []string{"first 1", "first 2", "first 3", "second 5"}; !slices.Equal(base.stored, want) || told != 1 {
			t.Errorf("stored %q, want %q; told %d times", base.stored, want, told)
		}
	})
}

// Letting go of what was read of a restored database fails in a panic: it is
// said, the queue stays closed, and the process goes on.
//
// What it costs when this fails: one fleet's restore ends the Engine, and
// every tool call of every fleet on the machine is refused.
func TestAPanicOverOneReplacedDatabaseEndsNoProcess(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		base := &copies{open: "first"}
		q := databaseclient.NewQueue(base.send, 5)
		var said []string
		q.Say = func(format string, a ...any) { said = append(said, fmt.Sprintf(format, a...)) }
		q.OnReplaced = func() { panic("no such fleet") }
		ctx, stop := context.WithCancel(t.Context())
		defer stop()
		go q.Run(ctx)
		read := spec.DatabaseMessage{Name: "Jobs"}
		if _, err := q.Send(t.Context(), read); err != nil {
			t.Fatal(err)
		}
		base.open = "second"
		if a, err := q.Send(t.Context(), read); err != nil || !errors.Is(a.Refused, spec.ErrDatabaseReplaced) {
			t.Errorf("a read of the restored database: %+v, %v", a, err)
		}
		synctest.Wait()
		if len(said) != 1 || !strings.Contains(said[0], "no such fleet") {
			t.Errorf("it said %q, want the panic once", said)
		}
		if a, err := q.Send(ctx, read); err != nil || !errors.Is(a.Refused, spec.ErrDatabaseReplaced) {
			t.Errorf("a read once it panicked: %+v, %v", a, err)
		}
	})
}
