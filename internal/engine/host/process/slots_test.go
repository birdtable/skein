package process

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// slotsDB is a machine's database that counts the writes of its slots' rows.
type slotsDB struct {
	machineDB
	mu     sync.Mutex
	writes int
	refuse error
}

func (d *slotsDB) ShowSlots(ctx context.Context, machine string, rows []spec.RoomHolding) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.refuse != nil {
		return d.refuse
	}
	d.writes++
	return d.machineDB.ShowSlots(ctx, machine, rows)
}

func (d *slotsDB) RoomHeld(ctx context.Context, machine string) ([]spec.RoomHolding, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.machineDB.RoomHeld(ctx, machine)
}

// since is how many writes there were since the last call.
func (d *slotsDB) since() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	n := d.writes
	d.writes = 0
	return n
}

// readSince is what the check queue's own row says of its reading, and who
// holds or waits there.
func (d *slotsDB) readSince(t *testing.T) (time.Time, []string) {
	t.Helper()
	rows, err := d.RoomHeld(t.Context(), "box")
	if err != nil {
		t.Fatal(err)
	}
	var read time.Time
	var jobs []string
	for _, r := range rows {
		if r.OfQueue() {
			read = r.Slot.ReadSince
		} else {
			jobs = append(jobs, r.Holder)
		}
	}
	return read, jobs
}

// The slots' rows are written once as an engine starts, as a job takes a
// slot or lets it go, and not while nothing moves, however long that is. A
// holder with no note yet is looked at again in 2 s, a write that failed is
// tried again as soon, and a database put in the place of the one it wrote
// gets the rows whole.
//
// What it costs when this fails: an idle machine writes a row each minute
// all night, or a reader is told a slot is held long after its job ended.
func TestTheSlotsRowsAreWrittenOnlyAsTheyChange(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		moved := make(chan struct{}, 1)
		var mu sync.Mutex // over q, looks and said
		q := spec.SlotQueue{Name: "check", Slots: 1}
		looks := 0
		var said []string
		c := Config{Machine: "box", Slots: JobSlots{
			Read: func() ([]spec.SlotQueue, error) {
				mu.Lock()
				defer mu.Unlock()
				looks++
				return []spec.SlotQueue{q}, nil
			},
			Moved: func() <-chan struct{} { return moved },
		}, Say: func(format string, a ...any) {
			mu.Lock()
			defer mu.Unlock()
			said = append(said, fmt.Sprintf(format, a...))
		}}
		db := &slotsDB{}
		f := NewFleets(time.Now)
		f.machine = db
		run := func() (stop func()) {
			ctx, cancel := context.WithCancel(t.Context())
			done := make(chan struct{})
			go func() { defer close(done); f.keepsSlots(ctx, c, time.Now) }()
			return func() { cancel(); <-done }
		}
		wait := func(d time.Duration) {
			time.Sleep(d) //nolint:forbidigo // the synctest bubble's clock: no real time passes
			synctest.Wait()
		}
		now := func(holders ...spec.SlotHolder) {
			mu.Lock()
			q.Status.Holders = holders
			mu.Unlock()
			moved <- struct{}{}
			synctest.Wait()
		}
		wrote := func(what string, want int) {
			t.Helper()
			if got := db.since(); got != want {
				t.Errorf("%s: %d writes, want %d", what, got, want)
			}
		}
		looked := func() int {
			mu.Lock()
			defer mu.Unlock()
			n := looks
			looks = 0
			return n
		}

		stop := run()
		synctest.Wait()
		wrote("the start", 1)
		first, _ := db.readSince(t)
		looked()
		wait(8 * time.Hour)
		wrote("eight quiet hours", 0)
		if n := looked(); n > 8*60 {
			t.Errorf("it looked %d times in eight quiet hours, want at most once a minute", n)
		}

		held := spec.SlotHolder{PID: 41, Command: "go test", Since: time.Now()}
		now(held)
		wrote("a job took the slot", 1)
		held.Progress = time.Now()
		now(held)
		wrote("the job got on", 0)
		if read, jobs := db.readSince(t); !read.Equal(first) || !slices.Equal(jobs, []string{"check/0"}) {
			t.Errorf("read since %s with %v, want %s with the job's slot", read, jobs, first)
		}

		now(spec.SlotHolder{Command: spec.SlotUnread})
		wrote("a holder with no note", 1)
		mu.Lock()
		q.Status.Holders = nil
		mu.Unlock()
		wait(slotsAgain)
		wrote("let go with no file moving", 1)

		db.mu.Lock()
		db.refuse = errors.New("disk full")
		db.mu.Unlock()
		now(held)
		wait(3 * slotsAgain)
		wrote("while it can't be written", 0)
		db.mu.Lock()
		db.refuse = nil
		db.mu.Unlock()
		wait(slotsAgain)
		wrote("it can be written again", 1)
		mu.Lock()
		if len(said) != 2 || !strings.Contains(said[0], "disk full") || !strings.Contains(said[1], "kept again") {
			t.Errorf("said %q, want the refusal once and its end once", said)
		}
		mu.Unlock()
		stop()

		wait(time.Hour)
		stop = run()
		synctest.Wait()
		wrote("the engine started again", 1)
		if read, _ := db.readSince(t); !read.Equal(time.Now()) {
			t.Errorf("read since %s after a restart at %s", read, time.Now())
		}

		restored := &slotsDB{}
		f.mu.Lock()
		f.machine = nil
		f.mu.Unlock()
		wait(time.Minute)
		f.mu.Lock()
		f.machine = restored
		f.mu.Unlock()
		wait(slotsAgain)
		if _, jobs := restored.readSince(t); restored.since() != 1 || !slices.Equal(jobs, []string{"check/0"}) {
			t.Errorf("a restored database holds %v, want the job's slot in one write", jobs)
		}
		stop()
	})
}
