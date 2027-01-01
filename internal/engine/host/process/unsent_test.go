package process

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/birdtable/go-testkit"

	"github.com/birdtable/skein/internal/engine/host/door"
	"github.com/birdtable/skein/internal/facts/unsent"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// put is one event put in a fleet's database, with its content.
type put struct {
	e       spec.SpoolEvent
	content []byte
}

// takingDB is a fleet's database that hands on each event put in it.
type takingDB struct {
	fleetDB
	put chan put
}

func (d takingDB) PutEvent(_ context.Context, e spec.SpoolEvent, content []byte) error {
	d.put <- put{e, content}
	return nil
}

type taking struct {
	*opened
	put chan put
}

func (o taking) Fleet(ctx context.Context, name string) (FleetDatabase, error) {
	db, err := o.opened.Fleet(ctx, name)
	if err != nil {
		return nil, err
	}
	return takingDB{fleetDB: db.(fleetDB), put: o.put}, nil
}

// The running engine takes a turn start whose send failed into its fleet's
// database, a fleet it does not own too, its data too large for a row as
// content, and removes the file.
//
// What it costs when this fails: a dropped row stays dropped, and its
// session's rows are never read again.
func TestTheEngineTakesInAnUnsentEvent(t *testing.T) {
	t.Parallel()
	state := isolate.TempDir(t)
	big := strings.Repeat("x", unsent.MaxFields+1)
	held := unsent.Filled(spec.SpoolEvent{Project: "acme", Session: "s1", Kind: "turn.start", Src: "hook", Data: map[string]any{"prompt": big}})
	if _, err := unsent.Hold(state, held); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	dbs := taking{opened: &opened{}, put: make(chan put, 1)}
	done := make(chan error, 1)
	folder := filepath.Join(testkit.ShortDir(t), door.Folder)
	unsentOf := func() ([]string, error) { return unsent.Projects(state) }
	takeIn := func(fleet string, put func([]spec.EventPut) (int, error)) error {
		return unsent.TakeIn(state, fleet, put)
	}
	go func() {
		done <- Run(ctx, Config{Folder: folder, Databases: dbs, Unsent: unsentOf, TakeInFleet: takeIn})
	}()
	select {
	case p := <-dbs.put:
		if p.e.ID != held.ID || p.e.Session != "s1" || p.e.Data != nil || p.e.DataBytes != len(p.content) || !strings.Contains(string(p.content), big) {
			t.Errorf("took in %+v with %d bytes, want %s with its data as content", p.e, len(p.content), held.ID)
		}
	case err := <-done:
		t.Fatalf("the engine ended: %v", err)
	case <-time.After(10 * time.Second):
		t.Fatal("nothing was taken in within 10 s")
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if left, err := unsent.Sessions(state, "acme"); err != nil || len(left) != 0 {
		t.Errorf("left %v, %v", left, err)
	}
}

// A delay in taking events in is said as a delay: how many wait, how old the
// oldest is, that none is lost, and a line once they are taken in. The same
// cause is said once.
//
// What it costs when this fails: a log that says "could not be taken in" for
// a wait of seconds reads as lost events, and a person restarts a healthy
// Engine.
func TestADelayInTakingInIsSaidAsADelayWithNothingLost(t *testing.T) {
	t.Parallel()
	var said []string
	failing := true
	c := Config{
		Say: func(format string, a ...any) { said = append(said, fmt.Sprintf(format, a...)) },
		Unsent: func() ([]string, error) {
			if failing {
				return nil, context.DeadlineExceeded
			}
			return nil, nil
		},
		Waiting: func() (int, time.Time, error) { return 3, time.Now().Add(-42 * time.Second), nil },
	}
	var r takeRound
	for range 3 {
		r.run(t.Context(), c, &Fleets{})
	}
	failing = false
	r.run(t.Context(), c, &Fleets{})
	r.run(t.Context(), c, &Fleets{})
	if len(said) != 2 {
		t.Fatalf("said %d lines, want the delay once and the catch-up once: %q", len(said), said)
	}
	for _, want := range []string{"3 on disk", "oldest kept 42s ago", "none is lost", "every 2s", "context deadline exceeded"} {
		if !strings.Contains(said[0], want) {
			t.Errorf("the delay line %q lacks %q", said[0], want)
		}
	}
	if !strings.Contains(said[1], "are taken in") {
		t.Errorf("the catch-up line is %q", said[1])
	}
}

// The take-in sleeps until an unsent event is kept: with none it looks once
// a minute, for a notice that was lost; one kept is taken in at once; one
// that can't be taken in is tried again every 2 s until it is; and a fleet
// opened since has its folder watched.
//
// What it costs when this fails: an idle engine lists every fleet's folder
// every two seconds for as long as it runs, or a session's rows are not
// read until long after its event was kept.
func TestTheTakeInSleepsUntilAnEventIsKept(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		moved := make(chan struct{}, 1)
		var mu sync.Mutex // over looks and failing, which the take-in reads
		var looks []time.Duration
		var watched []string
		var failing bool
		start := time.Now()
		c := Config{
			Unsent: func() ([]string, error) {
				mu.Lock()
				defer mu.Unlock()
				looks = append(looks, time.Since(start))
				if failing {
					return nil, context.DeadlineExceeded
				}
				return nil, nil
			},
			UnsentMoved: func(fleets []string) <-chan struct{} { watched = fleets; return moved },
		}
		f := NewFleets(time.Now)
		f.open = func(string) (FleetDatabase, error) { return &timedDB{}, nil }
		ctx, stop := context.WithCancel(t.Context())
		done := make(chan struct{})
		go func() { defer close(done); f.takeIn(ctx, c) }()
		// taken is the looks since the last call: a look made before during's sleep counts in it.
		taken := func() []time.Duration {
			mu.Lock()
			defer mu.Unlock()
			got := looks
			looks = nil
			return got
		}
		synctest.Wait()
		taken() // the look at the start
		during := func(d time.Duration) []time.Duration {
			time.Sleep(d) //nolint:forbidigo // the synctest bubble's clock: no real time passes
			synctest.Wait()
			return taken()
		}
		if n := len(during(time.Hour)); n > 60 {
			t.Errorf("with none kept it looked %d times in an hour, want at most once a minute", n)
		}

		during(10 * time.Second) // off the minute
		mu.Lock()
		failing = true
		mu.Unlock()
		moved <- struct{}{}
		at := time.Since(start)
		if got, want := during(5*time.Second), []time.Duration{at, at + 2*time.Second, at + 4*time.Second}; !slices.Equal(got, want) {
			t.Errorf("one kept and not taken in was looked for at %v, want %v", got, want)
		}
		mu.Lock()
		failing = false
		mu.Unlock()
		if got := during(30 * time.Second); len(got) != 1 {
			t.Errorf("once taken in it looked %d times in 30 s, want the one that took it in", len(got))
		}

		f.mu.Lock()
		_, err := f.openOne("acme")
		f.mu.Unlock()
		synctest.Wait()
		if err != nil || !slices.Equal(watched, []string{"acme"}) {
			t.Errorf("acme opened (%v): watched %v, want acme's folder", err, watched)
		}
		stop()
		<-done
	})
}
