//go:build cgo

package main

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/birdtable/skein/internal/adapters/databaseclient"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// ends stops db's queue as the test ends, and waits until it has: a refused
// write is still being kept under the state folder once its caller has the
// answer, and the test's folders are removed next.
func ends(t *testing.T, db *database) {
	t.Helper()
	t.Cleanup(func() {
		db.stop()
		for {
			_, err := db.q.Send(context.Background(), aWrite())
			if err != nil && strings.Contains(err.Error(), "the queue of writes has stopped") {
				return
			}
			db.q.Reopen() // a restore nobody read on from answers at once
		}
	})
}

// A write that was stored and whose answer was lost is sent again and refused
// as there already, and what is held of its list is dropped all the same.
//
// What it costs when this fails: a notice stays out of what the Engine holds
// until another one is written, so a round asks a person the same thing again
// or never closes it.
func TestAWriteWhoseAnswerWasLostIsReadAtOnce(t *testing.T) {
	t.Parallel()
	a := askedFleet(t)
	a.fleetOf(t, 1)
	ctx, at := t.Context(), time.Date(2026, 1, 3, 3, 4, 5, 0, time.UTC)
	n := spec.Notice{Project: "acme", Ask: "a-lost", Channel: "ntfy", To: "hub", Kind: "ask",
		Agent: "builder-1", Text: "look", State: spec.NoticeHeld, Due: at, Created: at}
	queueAnswers(t, a.db)
	a.sent()
	var lost atomic.Bool
	a.do(func(name string) error {
		if name != "AddNotice" || lost.Swap(true) {
			return nil
		}
		return errors.Join(databaseclient.ErrNoAnswer, a.store.AddNotice(ctx, n)) // stored, and nobody hears of it
	})
	if err := a.db.AddNotice(ctx, n); !errors.Is(err, spec.ErrNoticeExists) {
		t.Fatalf("sent again it came to %v, want %v", err, spec.ErrNoticeExists)
	}
	if got, want := queueAnswers(t, a.db), queueAnswers(t, a.store); !reflect.DeepEqual(got, want) {
		t.Errorf("held %+v\nstored %+v", got, want)
	}
	if sent := a.sent(); !slices.Equal(sent, []string{"AddNotice", "AddNotice", "OpenNotices"}) {
		t.Errorf("sent %v, want the write twice and its list once", sent)
	}
}

// drops is how often a held list was dropped.
type drops int

func (d *drops) drop() { *d++ }

// Every list held of a fleet's database and of the machine's is dropped by
// each write that may move it, both when a try of it gets no answer and when
// the next is refused, and each list held has such a write.
//
// What it costs when this fails: the ledger's end, the hook events or the job
// runs are read as they were before a write whose answer was lost, so an
// agent whose turn ended reads as working until something else is written.
func TestALostOrRefusedWriteDropsEveryListItMoves(t *testing.T) {
	t.Parallel()
	state := isolate.TempDir(t)
	for what, c := range map[string]struct {
		held heldTables
		by   map[string][]string
	}{
		"a fleet's":     {(&kept{}).tables(), movedBy},
		"the machine's": {(&machineDatabase{}).tables(), machineMovedBy},
	} {
		moved := map[string]bool{}
		for _, write := range spec.DatabaseWrites() {
			tables, known := c.by[write] // one it does not name may move any
			synctest.Test(t, func(t *testing.T) {
				tries := 0
				db := wired(t, state, t.Logf, func(spec.DatabaseMessage) (spec.DatabaseAnswer, error) {
					if tries++; tries == 1 {
						return spec.DatabaseAnswer{}, databaseclient.ErrNoAnswer
					}
					return spec.DatabaseAnswer{Refused: spec.RefusalOf(errors.New("it is there already"))}, nil
				})
				defer db.stop()
				counted := heldTables{}
				for table := range c.held {
					counted[table] = new(drops)
				}
				db.holds(counted, c.by)
				if a, err := db.q.Send(t.Context(), spec.DatabaseMessage{Name: write}); err != nil || a.Refused == nil {
					t.Fatalf("%s %s: %+v, %v, want it refused", what, write, a, err)
				}
				for table, d := range counted {
					want := drops(0)
					if !known || slices.Contains(tables, table) {
						want, moved[table] = 2, true
					}
					if got := *d.(*drops); got != want {
						t.Errorf("%s %s was dropped %d times by %s lost and then refused, want %d", what, table, got, write, want)
					}
				}
			})
		}
		for table := range c.held {
			if !moved[table] {
				t.Errorf("no write drops %s %s", what, table)
			}
		}
	}
}
