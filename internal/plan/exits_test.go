package plan

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// fakeExits is an exit watch a test ends processes in.
type fakeExits struct {
	out     chan spec.ProcExit
	watched []spec.ProcExit
	gone    map[int]bool
	err     error
	ended   error // why the watch ended
}

func (f *fakeExits) Err() error { return f.ended }

func (f *fakeExits) Exits() <-chan spec.ProcExit { return f.out }

func (f *fakeExits) Watch(pid int, start string) (bool, error) {
	if f.err != nil {
		return false, f.err
	}
	f.watched = append(f.watched, spec.ProcExit{PID: pid, Start: start})
	return !f.gone[pid], nil
}

// An agent's process wakes one round as it ends, naming the agent: one
// that ends while it is watched, and one that had ended before it could be.
// A round that reads the same process again watches it no second time, an
// end of a process its agent no longer has wakes none, and one that could
// not be watched is tried again.
//
// What it costs when this fails: a crashed agent waits minutes for the
// safety round, or a dead one whose session is still listed runs round
// after round.
func TestAnAgentsProcessEndWakesOneRoundForIt(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		f := &fakeExits{out: make(chan spec.ProcExit), gone: map[int]bool{9: true}, err: errors.New("too many open files")}
		e, ch := NewEnds(f, func(err error) { t.Errorf("said %v of a watch that runs", err) }), make(chan Event, 8)
		go e.Trigger(ctx, ch)
		watch := func(agent string, pid int, start string) error { return e.Watch(ctx, agent, pid, start) }
		if watch("hub", 7, "a") == nil {
			t.Error("a process that could not be watched is not said")
		}
		f.err = nil
		for range 2 { // each round hands every agent it read
			for agent, pid := range map[string]int{"hub": 7, "builder": 9} {
				if err := watch(agent, pid, "a"); err != nil {
					t.Fatal(err)
				}
			}
		}
		if len(f.watched) != 2 {
			t.Errorf("watched %v, want each process once", f.watched)
		}
		synctest.Wait()
		if got := <-ch; got.Agent != "builder" || len(ch) != 0 {
			t.Errorf("woken for %+v and %d more, want builder alone, whose process had ended", got, len(ch))
		}
		if err := watch("builder", 11, "b"); err != nil { // it was started again
			t.Fatal(err)
		}
		f.out <- spec.ProcExit{PID: 9, Start: "a"}
		f.out <- spec.ProcExit{PID: 7, Start: "a"}
		synctest.Wait()
		if got := <-ch; got.Agent != "hub" || got.Why != "changed: the process of hub ended" || len(ch) != 0 {
			t.Errorf("woken for %+v and %d more, want hub alone", got, len(ch))
		}
		if err := watch("hub", 7, "a"); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		if len(ch) != 0 || len(f.watched) != 3 {
			t.Errorf("a dead process still listed woke %d rounds, watched %v", len(ch), f.watched)
		}
	})
}

// A watch that fails is said once, with why, and an agent found ended
// already still wakes its round. One that ends with the worker says nothing.
//
// What it costs when this fails: crashes are found minutes late for the
// rest of the worker's life, and nobody is told the notice is gone (R9).
func TestAWatchOfProcessesThatFailsSaysSo(t *testing.T) {
	t.Parallel()
	for _, stopped := range []bool{false, true} {
		synctest.Test(t, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			f := &fakeExits{out: make(chan spec.ProcExit), gone: map[int]bool{9: true}, ended: errors.New("epoll_wait: bad file descriptor")}
			var said []error
			e, ch := NewEnds(f, func(err error) { said = append(said, err) }), make(chan Event, 8)
			go e.Trigger(ctx, ch)
			if stopped {
				cancel()
			}
			close(f.out)
			synctest.Wait()
			if stopped {
				if len(said) != 0 {
					t.Errorf("the worker stopped, and it said %v", said)
				}
				return
			}
			if len(said) != 1 || !errors.Is(said[0], f.ended) {
				t.Errorf("the watch failed and it said %v, want why, once", said)
			}
			if err := e.Watch(ctx, "builder", 9, "a"); err != nil {
				t.Fatal(err)
			}
			synctest.Wait()
			if len(ch) != 1 {
				t.Errorf("an agent already ended woke %d rounds after the watch failed, want 1", len(ch))
			}
		})
	}
}
