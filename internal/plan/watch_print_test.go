package plan

import (
	"context"
	"io/fs"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/birdtable/skein/internal/kernel/fingerprint"
)

// A file the roster's load read that moves starts one round, named by its
// path, and starts no other until a round hands back a print of its own; a
// print that stands, or none, starts nothing, and neither does one of a file
// written just before its read that has not moved since.
//
// What it costs when this fails: a change to machine.toml or a kind's file
// waits for the safety round, or a file that keeps moving runs a round each
// poll, back to back.
func TestAMovedPrintStartsOneRoundUntilTheNext(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		var mu sync.Mutex
		size := map[string]int64{"/r/skein.toml": 1, "/r/machine.toml": 1}
		stat := func(path string) (fs.FileInfo, error) {
			mu.Lock()
			defer mu.Unlock()
			return file{size: size[path]}, nil
		}
		resize := func(path string, n int64) {
			mu.Lock()
			defer mu.Unlock()
			size[path] = n
		}
		take := func(began time.Time) *fingerprint.Print {
			p := fingerprint.Take(stat, began, []string{"/r/skein.toml", "/r/machine.toml"})
			return &p
		}
		var latest atomic.Pointer[fingerprint.Print]
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		ch := make(chan Event, 4)
		go Moves(time.Second, latest.Load, nil)(ctx, ch)
		pass(time.Second) // no print yet
		// the files' time is the zero time, so a read begun then is young
		young := take(time.Time{})
		if young.Settled() {
			t.Fatal("the young print is settled")
		}
		latest.Store(young)
		pass(time.Second)
		latest.Store(take(time.Now()))
		pass(time.Second)
		select {
		case why := <-ch:
			t.Fatalf("fired for a print that stands: %+v", why)
		default:
		}
		resize("/r/machine.toml", 2)
		pass(3 * time.Second)
		if got := len(ch); got != 1 {
			t.Fatalf("%d rounds for one move, want 1", got)
		}
		if why := (<-ch).Why; why != "changed: /r/machine.toml" {
			t.Errorf("why = %q", why)
		}
		latest.Store(take(time.Now())) // the round's own print
		pass(time.Second)
		if len(ch) != 0 {
			t.Fatalf("fired for the round's own print: %+v", <-ch)
		}
		resize("/r/skein.toml", 2)
		pass(time.Second)
		if why := (<-ch).Why; why != "changed: /r/skein.toml" {
			t.Errorf("why = %q", why)
		}
	})
}

// A roster's file that is told moved starts its round one poll later, and a
// move that was not told within a minute. While nothing is told, its files
// are looked at once a minute and not each poll; while the round that reads a
// move has not handed back its print, each poll, so its new files are watched
// as soon as it has. One that can't be watched is looked at each poll.
//
// What it costs when this fails: a fleet at rest wakes every 2 seconds for
// files nobody touched, or a cap raised in skein.toml waits for the safety
// round.
func TestAToldMoveStartsARoundAndAnUntoldOneWithinAMinute(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		var size, looks atomic.Int64
		stat := func(path string) (fs.FileInfo, error) {
			looks.Add(1)
			if path != "skein.toml" {
				return nil, fs.ErrNotExist
			}
			return file{size: size.Load()}, nil
		}
		take := func() *fingerprint.Print {
			p := fingerprint.Take(stat, time.Now(), []string{"skein.toml"})
			return &p
		}
		var latest atomic.Pointer[fingerprint.Print]
		latest.Store(take())
		moved := make(chan struct{}, 1)
		var refuse atomic.Bool
		told := func(paths []string) <-chan struct{} {
			if len(paths) != 1 || paths[0] != "skein.toml" {
				t.Errorf("watched %q", paths)
			}
			if refuse.Load() {
				return nil
			}
			return moved
		}
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		ch := make(chan Event, 4)
		go Moves(time.Second, latest.Load, told)(ctx, ch)
		rounds := func(what string, want int) {
			t.Helper()
			if got := len(ch); got != want {
				t.Fatalf("%s: %d rounds, want %d", what, got, want)
			}
			for range want {
				<-ch
			}
		}
		pass(time.Millisecond)
		looks.Store(0)
		pass(59 * time.Second)
		rounds("nothing moved", 0)
		if n := looks.Load(); n != 0 {
			t.Errorf("%d looks in 59 s with nothing told, want none", n)
		}

		size.Add(1)
		moved <- struct{}{}
		pass(1100 * time.Millisecond)
		rounds("told", 1)

		latest.Store(take()) // the round's own print, watched at the next poll
		pass(1100 * time.Millisecond)
		size.Add(1)
		pass(50 * time.Second)
		rounds("not told, and not a minute yet", 0)
		pass(10 * time.Second)
		rounds("not told for a minute", 1)

		refuse.Store(true)
		latest.Store(take())
		pass(1100 * time.Millisecond)
		size.Add(1)
		pass(1100 * time.Millisecond)
		rounds("can't be watched", 1)
	})
}

// file is a stat's answer of a size alone, its time the zero time.
type file struct{ size int64 }

func (f file) Name() string       { return "f" }
func (f file) Size() int64        { return f.size }
func (f file) Mode() fs.FileMode  { return 0 }
func (f file) ModTime() time.Time { return time.Time{} }
func (f file) IsDir() bool        { return false }
func (f file) Sys() any           { return nil }
