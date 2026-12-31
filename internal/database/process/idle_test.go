package process_test

import (
	"testing"
	"time"

	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/database/process"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// A fleet's database nobody uses is closed and its next call opens it again.
// The machine's stays open.
//
// What it costs when this fails: every fleet ever asked for stays in memory,
// or a fleet's database is gone once it was closed.
func TestAnUnusedFleetDatabaseIsClosedAndOpensAgain(t *testing.T) {
	t.Parallel()
	o := &opener{opened: map[string]int{}}
	said := make(chan string, 8)
	p := serve(t, process.Config{
		State: isolate.TempDir(t), Sockets: testkit.ShortDir(t), Databases: o, Waiting: func() (int, error) { return 0, nil },
		Rest: hang, IdleClose: 50 * time.Millisecond,
		Say: func(format string, _ ...any) { said <- format },
	})
	closed := func() {
		t.Helper()
		select {
		case <-said:
		case <-time.After(hang):
			t.Fatal("the unused database is not closed")
		}
	}
	for _, name := range []string{spec.MachineDatabaseName, "fleet-acme"} {
		if err := p.Open(t.Context(), name); err != nil {
			t.Fatal(err)
		}
	}
	closed()
	if err := p.Open(t.Context(), "fleet-acme"); err != nil {
		t.Fatal(err)
	}
	closed()
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.opened["fleet-acme"] != 2 || o.opened[spec.MachineDatabaseName] != 1 || len(o.closed) != 2 || o.closed[0] != "fleet-acme" || o.closed[1] != "fleet-acme" {
		t.Errorf("opened %v, closed %v", o.opened, o.closed)
	}
}
