package read_test

import (
	"context"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/fact"
	"github.com/birdtable/skein/internal/tooling/readtest"
	"github.com/birdtable/skein/internal/view/read"
)

// gatedStore holds every transcript's first read at Resume until open is
// closed, which stands in for a 700 MB file that takes seconds to parse.
type gatedStore struct {
	open chan struct{}
	mu   *sync.Mutex
	// starts is how many times each file's parse was started
	starts map[[2]uint64]int
}

func newGated() gatedStore {
	return gatedStore{open: make(chan struct{}), mu: &sync.Mutex{}, starts: map[[2]uint64]int{}}
}

func (g gatedStore) Resume(ctx context.Context, id fact.FileID) (fact.Held, bool, error) {
	g.mu.Lock()
	g.starts[[2]uint64{id.Dev, id.Ino}]++
	g.mu.Unlock()
	select {
	case <-g.open:
	case <-ctx.Done():
	}
	return fact.Held{}, false, nil
}
func (gatedStore) Note(fact.FileID, string, int64, int64, []byte, fact.Facts) {}
func (gatedStore) Refused(fact.FileID) bool                                   { return false }

// An answer waits for transcripts only as long as ReadBudget. A
// transcript still parsing then holds neither /api/v1/projects nor the
// snapshot: its agent's context is unread (null, never 0), the answer says
// why, and the next answer has it once the read is done.
//
// What it costs when this fails: the first load of the view waits for the
// largest transcript on the machine, 4 to 9 s, and shows nothing meanwhile.
func TestASlowTranscriptDoesNotHoldTheAnswerAndItsContextReadsUnread(t *testing.T) {
	g := newGated()
	cfg := readtest.Config(t)
	cfg.Store, cfg.ReadBudget = g, 100*time.Millisecond
	r := read.New(cfg)

	start := time.Now()
	if _, err := r.Home(bg); err != nil {
		t.Fatal(err)
	}
	s, err := r.Snapshot(bg, "acme", time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	if took := time.Since(start); took > 5*time.Second {
		t.Fatalf("the home and the snapshot took %v with every transcript held", took)
	}
	hub := agents(t, s)["hub"]
	if hub.Context != nil && hub.Context.Used != nil {
		t.Errorf("the context of a transcript not read is %d, want unread", *hub.Context.Used)
	}
	said := false
	for _, u := range s.Unread {
		said = said || strings.Contains(u.What, "hub's transcripts") && strings.Contains(u.Why, "still being read")
	}
	if !said {
		t.Errorf("nothing says hub's transcripts are still being read: %+v", s.Unread)
	}

	close(g.open)
	deadline := time.Now().Add(20 * time.Second)
	for {
		s, err = r.Snapshot(bg, "acme", time.Time{})
		if err != nil {
			t.Fatal(err)
		}
		if h := agents(t, s)["hub"]; h.Context != nil && h.Context.Used != nil && *h.Context.Used == 161408 {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("hub's context never read once the transcripts were: %+v", agents(t, s)["hub"].Context)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// A transcript left parsing past the budget is one parse: the requests that
// come while it runs wait on the cache's entry for it and never start
// another of the same file.
//
// What it costs when this fails: every poll of a view on a slow machine
// starts the 700 MB parse again, and the machine does nothing else.
func TestRequestsDuringASlowParseStartNoSecondParseOfTheFile(t *testing.T) {
	g := newGated()
	cfg := readtest.Config(t)
	cfg.Store, cfg.ReadBudget = g, 50*time.Millisecond
	r := read.New(cfg)
	t.Cleanup(func() { close(g.open); r.Close() })
	for range 4 {
		if _, err := r.Home(bg); err != nil {
			t.Fatal(err)
		}
		if _, err := r.Snapshot(bg, "acme", time.Time{}); err != nil {
			t.Fatal(err)
		}
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if len(g.starts) == 0 {
		t.Fatal("no transcript was started")
	}
	for id, n := range g.starts {
		if n != 1 {
			t.Errorf("file %v: %d parses started, want 1", id, n)
		}
	}
}

// Close returns once the reads under way are done, starts no more, and
// leaves no goroutine of the reader behind.
//
// What it costs when this fails: a view that is shut down leaves a parse
// running, or one that outlives the server it was started for.
func TestCloseAwaitsTheParsesUnderWayAndLeavesNoGoroutine(t *testing.T) {
	before := runtime.NumGoroutine()
	g := newGated()
	cfg := readtest.Config(t)
	cfg.Store, cfg.ReadBudget = g, 50*time.Millisecond
	r := read.New(cfg)
	if _, err := r.Home(bg); err != nil {
		t.Fatal(err)
	}
	closed := make(chan struct{})
	go func() { r.Close(); close(closed) }()
	select {
	case <-closed:
		t.Fatal("Close returned with a parse still under way")
	case <-time.After(200 * time.Millisecond):
	}
	close(g.open)
	select {
	case <-closed:
	case <-time.After(20 * time.Second):
		t.Fatal("Close did not return once the parses were done")
	}
	// nothing starts after Close, and what a request asks is said unread
	g.mu.Lock()
	n := len(g.starts)
	g.mu.Unlock()
	if _, err := r.Snapshot(bg, "acme", time.Time{}); err != nil {
		t.Fatal(err)
	}
	g.mu.Lock()
	if len(g.starts) != n {
		t.Errorf("%d files started before Close, %d after", n, len(g.starts))
	}
	g.mu.Unlock()
	deadline := time.Now().Add(5 * time.Second)
	for runtime.NumGoroutine() > before && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if got := runtime.NumGoroutine(); got > before {
		buf := make([]byte, 1<<16)
		t.Errorf("%d goroutines before, %d after Close:\n%s", before, got, buf[:runtime.Stack(buf, true)])
	}
}
