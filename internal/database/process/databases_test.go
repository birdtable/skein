package process

import (
	"context"
	"io"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// told is a database that says on it when it is closed.
type told chan struct{}

func (c told) Open(context.Context, string) (io.Closer, error) { return c, nil }

func (c told) Close() error { close(c); return nil }

// As the process ends, an order of upkeep under way is told to stop, its
// database is closed only once it has, and no other order begins.
//
// What it costs when this fails: a database is closed under its own backup or
// compaction, or the process waits for a long one to end by itself.
func TestNoDatabaseClosesUnderAnOrder(t *testing.T) {
	t.Parallel()
	const hang = time.Minute // a wait past it is a hang, not a limit
	ctx, end := context.WithCancel(t.Context())
	defer end()
	db := make(told)
	all := newDatabases(ctx, db, func() func() { return func() {} }, func(string, []spec.Moved) {})
	order, done, err := all.order(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := all.database(order, "machine"); err != nil {
		t.Fatal(err)
	}
	end()
	select {
	case <-order.Done():
	case <-time.After(hang):
		t.Fatal("the order is not told that the process ends")
	}
	closed := make(chan error, 1)
	go func() { closed <- all.close(func(string) error { return nil }) }()
	select {
	case <-db:
		t.Error("the database was closed under the order")
	case <-time.After(100 * time.Millisecond): // long enough for a close that waits for nothing
	}
	if _, _, err := all.order(t.Context()); err == nil {
		t.Error("an order began while the process ends")
	}
	done()
	select {
	case err := <-closed:
		if err != nil {
			t.Error(err)
		}
	case <-time.After(hang):
		t.Fatal("it does not close once the order is done")
	}
	<-db
}
