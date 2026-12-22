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
		go Moves(time.Second, latest.Load)(ctx, ch)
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

// file is a stat's answer of a size alone, its time the zero time.
type file struct{ size int64 }

func (f file) Name() string       { return "f" }
func (f file) Size() int64        { return f.size }
func (f file) Mode() fs.FileMode  { return 0o600 }
func (f file) ModTime() time.Time { return time.Time{} }
func (f file) IsDir() bool        { return false }
func (f file) Sys() any           { return nil }
