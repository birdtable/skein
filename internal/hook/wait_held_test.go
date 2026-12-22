package hook

import (
	"context"
	"errors"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/birdtable/skein/internal/facts/inbox"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// heldReads is the Engine's held read as the wait calls it: each call, and
// what answers the one open.
type heldReads struct {
	afters []int
	wake   chan int
}

func (h *heldReads) hold(ctx context.Context, after int, wait time.Duration) (int, error) {
	h.afters = append(h.afters, after)
	select {
	case mark := <-h.wake:
		return mark, nil
	case <-ctx.Done():
		return after, ctx.Err()
	case <-time.After(wait):
		return after, nil
	}
}

// waiting starts the wait at a stop in a bubble, its read held by hold, and
// is its exit once it ends.
func waiting(x *fixture, hold func(context.Context, int, time.Duration) (int, error)) <-chan int {
	x.d.Watchers = watchers(x.d.Dirs, x.d.Says, func(spec.Event, map[string]any) {})
	x.d.Wait = WaitClock{Ended: func() bool { return false }, Hold: hold}
	code := make(chan int, 1)
	go func() { code <- x.run(EvStop, WaitAtStop, `{"session_id": "s-1"}`) }()
	return code
}

// An idle session's wait holds one read at the Engine and makes no other
// call while nothing comes, for an hour; a note wakes the session within a
// second of it.
//
// What it costs when this fails: every idle session asks the Engine over and
// over, so a fleet at rest is never at rest, or its note waits.
//
//nolint:paralleltest // serial: newFixture sets the environment
func TestAnIdleWaitIsOneHeldReadAndWakesOnANote(t *testing.T) {
	x := newFixture(t, "builder-2", "building")
	synctest.Test(t, func(t *testing.T) {
		h := &heldReads{wake: make(chan int)}
		code := waiting(x, h.hold)
		time.Sleep(time.Hour) //nolint:forbidigo // the synctest bubble's clock: no real time passes
		synctest.Wait()
		if len(h.afters) != 1 {
			t.Fatalf("an hour idle made %d calls, want the one held read", len(h.afters))
		}
		if err := inbox.Post(t.Context(), x.d.Dirs, "acme", "builder-2", inbox.Note{ID: "send-1", At: at, From: "hub", Text: "take #12"}); err != nil {
			t.Fatal(err)
		}
		h.wake <- 1
		time.Sleep(time.Second) //nolint:forbidigo // the synctest bubble's clock: no real time passes
		synctest.Wait()
		select {
		case got := <-code:
			if got != 2 || !strings.Contains(x.err.String(), "take #12") {
				t.Errorf("the note did not wake the session: exit %d, %q", got, x.err.String())
			}
		default:
			t.Fatal("1s after its note the session still waits")
		}
	})
}

// A note the Engine tells of that the session is not handed, as while the
// operator is focused on it, is waited past, never asked for again and
// again; and a newer stop's wait ends this one.
//
// What it costs when this fails: a note a focus holds back spins the wait
// and the Engine until the focus ends.
//
//nolint:paralleltest // serial: newFixture sets the environment
func TestAWaitDoesNotSpinOnWhatItCannotDeliver(t *testing.T) {
	x := newFixture(t, "builder-2", "building")
	synctest.Test(t, func(t *testing.T) {
		h := &heldReads{wake: make(chan int)}
		code := waiting(x, h.hold)
		h.wake <- 9           // told of mark 9, and the inbox has nothing to hand
		time.Sleep(time.Hour) //nolint:forbidigo // the synctest bubble's clock: no real time passes
		synctest.Wait()
		if len(h.afters) != 2 || h.afters[1] != 9 {
			t.Errorf("reads were held past %v, want past 0 and then 9 alone", h.afters)
		}
		if err := claimWait(x.d, "a newer stop"); err != nil {
			t.Fatal(err)
		}
		if got := <-code; got != 0 || x.err.Len() != 0 {
			t.Errorf("a replaced wait: exit %d, %q", got, x.err.String())
		}
	})
}

// With no read to hold, an Engine that is down or one that answers at once,
// the wait looks at the files as it did, so a note still wakes the session
// within a look, and it asks the Engine less and less often.
//
// What it costs when this fails: an Engine that is down leaves an idle
// session deaf to its notes, or every idle session dials it without end.
//
//nolint:paralleltest // serial: newFixture sets the environment
func TestAWaitWithNoReadToHoldLooksAtTheFiles(t *testing.T) {
	for name, err := range map[string]error{"down": errors.New("skein-engine is down"), "answers at once": nil} {
		t.Run(name, func(t *testing.T) {
			x := newFixture(t, "builder-2", "building")
			synctest.Test(t, func(t *testing.T) {
				calls := 0
				code := waiting(x, func(_ context.Context, after int, _ time.Duration) (int, error) {
					calls++
					return after, err
				})
				time.Sleep(time.Hour) //nolint:forbidigo // the synctest bubble's clock: no real time passes
				synctest.Wait()
				if calls < 2 || calls > 70 {
					t.Errorf("an hour with no read to hold made %d tries, want about one a minute", calls)
				}
				if err := inbox.Post(t.Context(), x.d.Dirs, "acme", "builder-2", inbox.Note{ID: "send-1", At: at, From: "hub", Text: "take #12"}); err != nil {
					t.Fatal(err)
				}
				time.Sleep(3 * time.Second) //nolint:forbidigo // the synctest bubble's clock: no real time passes
				synctest.Wait()
				select {
				case got := <-code:
					if got != 2 || !strings.Contains(x.err.String(), "take #12") {
						t.Errorf("the note did not wake the session: exit %d, %q", got, x.err.String())
					}
				default:
					t.Fatal("3s after its note the session still waits, want it woken within a look")
				}
			})
		})
	}
}
