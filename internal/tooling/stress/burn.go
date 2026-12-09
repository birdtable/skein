package main

// The loader: one busy goroutine per CPU, in the harness's own process and never in the test's,
// so a run of the test is judged on a machine with every core taken. Every goroutine ends when
// its context does: at the run's end, on a signal, or when the harness's parent is gone.

import (
	"context"
	"os"
	"sync"
	"sync/atomic"
	"time"
)

// period is one cycle of a burner: busy for duty of it, asleep for the rest.
const period = 10 * time.Millisecond

// Burners are the loader's goroutines.
type Burners struct {
	wg      sync.WaitGroup
	running atomic.Int32
}

// Burn starts n busy goroutines that spin duty (0 to 1) of every period until ctx ends.
func Burn(ctx context.Context, n int, duty float64) *Burners {
	b := &Burners{}
	busy := time.Duration(float64(period) * min(max(duty, 0), 1))
	for range n {
		b.wg.Add(1)
		b.running.Add(1)
		go func() {
			defer b.wg.Done()
			defer b.running.Add(-1)
			for ctx.Err() == nil {
				end := time.Now().Add(busy)
				for time.Now().Before(end) && ctx.Err() == nil {
				}
				if rest := period - busy; rest > 0 {
					select {
					case <-ctx.Done():
					case <-time.After(rest):
					}
				}
			}
		}()
	}
	return b
}

// Running is how many burners have not ended.
func (b *Burners) Running() int { return int(b.running.Load()) }

// Wait returns when every burner has ended; ctx must end first.
func (b *Burners) Wait() { b.wg.Wait() }

// WatchParent calls stop once the parent process is not the one the harness started under: a
// harness whose task was killed leaves no burner behind.
func WatchParent(ctx context.Context, stop context.CancelFunc, ppid func() int, every time.Duration) {
	first := ppid()
	go func() {
		t := time.NewTicker(every)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				if ppid() != first {
					stop()
					return
				}
			}
		}
	}()
}

// parentPID is the real parent's pid.
func parentPID() int { return os.Getppid() }
