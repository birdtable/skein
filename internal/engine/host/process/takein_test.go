package process

import (
	"context"
	"reflect"
	"slices"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// starved is a fleet's database whose intake never gets a turn, as a busy
// writer's does not: a later put waits until its caller stops waiting.
type starved struct {
	decided
	put []string
}

func (s *starved) PutEvent(_ context.Context, e spec.SpoolEvent, _ []byte) error {
	s.put = append(s.put, e.ID)
	return nil
}

func (*starved) PutEventLater(ctx context.Context, _ spec.SpoolEvent, _ []byte) error {
	<-ctx.Done()
	return ctx.Err()
}

// A take-in a call waits on writes each event as a request, not behind the
// requests on the intake.
//
// What it costs when this fails: a binding read waits out the take-in's two
// seconds whenever an event is unsent and the writer is busy.
func TestATakeInACallWaitsOnIsNotWrittenOnTheIntake(t *testing.T) {
	t.Parallel()
	db := &starved{decided: acmeDB()}
	fl := NewFleets(time.Now)
	fl.open = func(string) (FleetDatabase, error) { return db, nil }
	fl.has = func(string) (bool, error) { return true, nil }
	var failed error
	fl.takeFleet = func(fleet string, put func([]spec.EventPut) (int, error)) error {
		_, failed = put([]spec.EventPut{{Event: spec.SpoolEvent{ID: "e1", Project: fleet}}})
		return failed
	}
	fl.TakeIn(t.Context(), "acme")
	if failed != nil || !slices.Equal(db.put, []string{"e1"}) {
		t.Errorf("took in %v, %v, want e1 written as a request", db.put, failed)
	}
}

// together is a fleet's database that takes several events in one write, and
// says which writes it had and how many of them ran at once.
type together struct {
	decided
	mu       sync.Mutex
	writes   [][]string
	now, top int
	hold     chan struct{} // where set, a later write lasts until it is closed
}

func (*together) Together(puts []spec.EventPut) int { return len(puts) }

func (d *together) PutEvents(_ context.Context, puts []spec.EventPut) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	var ids []string
	for _, p := range puts {
		ids = append(ids, p.Event.ID)
	}
	d.writes = append(d.writes, ids)
	return nil
}

func (d *together) PutEventsLater(ctx context.Context, puts []spec.EventPut) error {
	d.mu.Lock()
	d.now++
	d.top = max(d.top, d.now)
	d.mu.Unlock()
	if d.hold != nil {
		<-d.hold
	}
	d.mu.Lock()
	d.now--
	d.mu.Unlock()
	return d.PutEvents(ctx, puts)
}

// takingTogether is Fleets over db with acme's unsent events in files, whose
// names left answers.
func takingTogether(db FleetDatabase, ids ...string) (fl *Fleets, left func() []string) {
	fl = NewFleets(time.Now)
	fl.open = func(string) (FleetDatabase, error) { return db, nil }
	fl.has = func(string) (bool, error) { return true, nil }
	var mu sync.Mutex
	files := ids
	left = func() []string {
		mu.Lock()
		defer mu.Unlock()
		return slices.Clone(files)
	}
	fl.takeFleet = func(fleet string, put func([]spec.EventPut) (int, error)) error {
		var puts []spec.EventPut
		for _, id := range left() {
			puts = append(puts, spec.EventPut{Event: spec.SpoolEvent{ID: id, Project: fleet}})
		}
		if len(puts) == 0 {
			return nil
		}
		n, err := put(puts)
		mu.Lock()
		defer mu.Unlock()
		files = slices.DeleteFunc(slices.Clone(files), func(id string) bool {
			return slices.ContainsFunc(puts[:n], func(p spec.EventPut) bool { return p.Event.ID == id })
		})
		return err
	}
	return fl, left
}

// Two take-ins of a fleet that no call waits on take turns, so the second
// finds the first's files gone and each event is written once, all in one
// write; a take-in a call waits on takes no turn and is not held by one.
//
// What it costs when this fails: a notice of a file and the call that left it
// write each event twice, or a binding's read waits out a slow take-in.
func TestTakeInsNoCallWaitsOnTakeTurnsAndACallTakesNone(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		db := &together{decided: acmeDB(), hold: make(chan struct{})}
		fl, left := takingTogether(db, "e1", "e2")
		var both sync.WaitGroup
		for range 2 {
			both.Go(func() {
				if err := fl.takeLater(t.Context(), "acme"); err != nil {
					t.Error(err)
				}
			})
		}
		synctest.Wait() // one is in its write, the other waits for its turn
		fl.TakeIn(t.Context(), "acme")
		if want := [][]string{{"e1", "e2"}}; !reflect.DeepEqual(db.writes, want) || len(left()) != 0 {
			t.Errorf("a call's take-in beside one that hangs wrote %q and left %q, want %q", db.writes, left(), want)
		}
		close(db.hold)
		both.Wait()
		if db.top != 1 || len(db.writes) != 2 {
			t.Errorf("%d take-ins wrote at once, %q, want one at a time and the second to find nothing", db.top, db.writes)
		}
	})
}

// A look at the unsent events leaves a fleet's to a hook call under way that
// is still keeping its own, which takes in all of them as it ends; a call that
// hangs is not waited for longer than unsentAgain.
//
// What it costs when this fails: a tool call's two events are two transactions,
// or a hook call that hangs keeps its fleet's events from the record.
func TestALookLeavesAFleetsEventsToTheCallUnderWay(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		lasts time.Duration
		after []string // what is left once the look has passed
	}{
		"it ends":  {0, []string{"e1", "e2"}},
		"it hangs": {unsentAgain, nil},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				db := &together{decided: acmeDB()}
				fl, left := takingTogether(db, "e1", "e2")
				ended := fl.answering(t.Context(), "acme")
				<-time.After(c.lasts)
				var r takeRound
				r.run(t.Context(), Config{Unsent: func() ([]string, error) { return []string{"acme"}, nil }}, fl)
				if got := left(); !slices.Equal(got, c.after) || r.left != (c.after != nil) {
					t.Errorf("the look left %q, a call taking them in: %v, want %q", got, r.left, c.after)
				}
				ended()
				synctest.Wait()
				if want := [][]string{{"e1", "e2"}}; !reflect.DeepEqual(db.writes, want) || len(left()) != 0 || len(fl.plain) != 0 {
					t.Errorf("wrote %q and left %q with %d calls under way, want %q", db.writes, left(), len(fl.plain), want)
				}
			})
		})
	}
}
