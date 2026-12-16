package capture

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/adapters/runtime/claude/transcript"
	transcriptfact "github.com/birdtable/skein/internal/kernel/fact"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// lastHeld is a record that keeps, of each file, only where it stopped and
// the parser's state there: what a restart resumes from, and nothing the
// count of a feed's own allocation would take in.
type lastHeld struct {
	mu   sync.Mutex
	down atomic.Bool // the Engine does not answer a read of where a file is held
	last map[[2]uint64]spec.FactNote
}

func (r *lastHeld) PutFacts(_ context.Context, _ string, notes []spec.FactNote, _ []spec.FactSweep) (spec.FactRound, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.last == nil {
		r.last = map[[2]uint64]spec.FactNote{}
	}
	var out spec.FactRound
	for _, n := range notes {
		if k := [2]uint64{n.ID.Dev, n.ID.Ino}; n.State != nil {
			r.last[k] = spec.FactNote{To: n.To, State: n.State}
		}
		out.Written = append(out.Written, n.ID)
	}
	return out, nil
}

func (r *lastHeld) FactsHeld(_ context.Context, _ string, id transcriptfact.FileID, _ spec.FactRead) (transcriptfact.Held, bool, error) {
	if r.down.Load() {
		return transcriptfact.Held{}, false, spec.ErrEngineDown
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	n, ok := r.last[[2]uint64{id.Dev, id.Ino}]
	return transcriptfact.Held{State: n.State, Offset: n.To}, ok, nil
}

// toolTurns appends to p tool calls and their results, from call number
// first on, until it has written at least size bytes, and returns the next
// call's number.
func toolTurns(t *testing.T, p string, first int, size int64) int {
	t.Helper()
	f, err := os.OpenFile(p, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	w := bufio.NewWriterSize(f, 1<<20)
	at := time.Date(2026, 12, 9, 6, 0, 0, 0, time.UTC)
	i := first
	for n := int64(0); n < size; i++ {
		ts := at.Add(time.Duration(i) * time.Second).Format(time.RFC3339)
		k, err := fmt.Fprintf(w, `{"sessionId":"s1","type":"assistant","timestamp":%q,"message":{"id":"m%d","role":"assistant","model":"claude-opus-5-5","content":[{"type":"tool_use","id":"u%d","name":"Bash","input":{"command":"go test ./internal/... -run TestThing%d","description":"run the gate"}}],"usage":{"input_tokens":3,"output_tokens":5,"cache_read_input_tokens":80000,"cache_creation_input_tokens":0}}}`+"\n"+
			`{"sessionId":"s1","type":"user","timestamp":%q,"message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"u%d","content":"ok  \tgithub.com/acme/shop/internal/thing\t0.412s"}]}}`+"\n", ts, i, i, i, ts, i)
		if err != nil {
			t.Fatal(err)
		}
		n += int64(k)
	}
	if err := w.Flush(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	return i
}

// allocated is the bytes fn allocates, the whole process's.
func allocated(fn func()) int64 {
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	fn()
	runtime.ReadMemStats(&after)
	return int64(after.TotalAlloc - before.TotalAlloc)
}

// A round reads a transcript's history once: what it allocates for a
// transcript of 50 MB that gained 1 KB is under 1 MB, in a worker that read
// the history and in one restarted since, which goes on from the record's
// checkpoint. The first read of the 50 MB is bounded too, at 60 times the
// file: each fact is weighed once to cut its note to the put's cap, and the
// recent calls a parser keeps cost no copy a call. Under the race detector
// the figures are logged and not judged.
//
// What it costs when this fails: a round of a fleet with long transcripts
// allocates gigabytes, and its feed step takes seconds, every round.
func TestAFeedReadsOnlyWhatATranscriptGained(t *testing.T) { //nolint:paralleltest // serial: it counts the process's allocation, which a test beside it adds to
	size := int64(50 << 20)
	if raceOn {
		size = 8 << 20
	}
	dir := isolate.TempDir(t)
	p := filepath.Join(dir, "s1.jsonl")
	next := toolTurns(t, p, 0, size)
	rows := &lastHeld{}
	worker := func() *Feed {
		return New(t.Context(), Options{Project: "tidy", Rows: rows, Reader: transcript.Reader{}, Machine: "box", After: time.Hour,
			Bound: func() time.Duration { return time.Hour }, Now: time.Now})
	}
	agents := []Agent{{Name: "builder-2", Folders: []string{dir}, Live: p}}
	round := func(f *Feed) int64 {
		t.Helper()
		var unread []string
		n := allocated(func() { unread = f.Round(t.Context(), agents) })
		if len(unread) > 0 {
			t.Fatalf("the round left unread: %v", unread)
		}
		return n
	}
	// over says a figure past its limit: an error, and under the race
	// detector, which allocates for its own shadow of every write, a line in
	// the log, since bytes allocated there measure the detector.
	// TestACutWeighsEachFactOnce holds the cut under race by what it marshals.
	over := func(format string, args ...any) {
		t.Helper()
		if raceOn {
			t.Logf("under race, not judged: "+format, args...)
			return
		}
		t.Errorf(format, args...)
	}
	f := worker()
	if n := round(f); n > 60*size {
		over("the first read of %d MB allocated %d MB, %.0f times the file; want 60 at most", size>>20, n>>20, float64(n)/float64(size))
	}
	next = toolTurns(t, p, next, 1<<10)
	if n := round(f); n > 1<<20 {
		over("1 KB appended allocated %d KB, want under 1 MB", n>>10)
	}
	toolTurns(t, p, next, 1<<10)
	if n := round(worker()); n > 1<<20 {
		over("a restarted worker read 1 KB appended for %d KB, want under 1 MB", n>>10)
	}
}

// A worker restarted with the Engine asks where each file is held before
// the Engine's door answers: that round reads nothing and says so once, and
// the next, with the door up, goes on from the record's checkpoint and reads
// only what the file gained, so no file is skipped for good and none is read
// from byte 0 for want of an answer.
//
// What it costs when this fails: every restart of the Engine has each of its
// workers read the fleet's transcripts from their start, gigabytes a round
// for a quarter of an hour.
func TestARestartBeforeTheDoorAnswersReadsNothingAndThenGoesOn(t *testing.T) { //nolint:paralleltest // serial: it counts the process's allocation, which a test beside it adds to
	size := int64(20 << 20)
	dir := isolate.TempDir(t)
	p := filepath.Join(dir, "s1.jsonl")
	next := toolTurns(t, p, 0, size)
	rows := &lastHeld{}
	worker := func() *Feed {
		return New(t.Context(), Options{Project: "tidy", Rows: rows, Reader: transcript.Reader{}, Machine: "box", After: time.Hour,
			Bound: func() time.Duration { return time.Hour }, Now: time.Now})
	}
	agents := []Agent{{Name: "builder-2", Folders: []string{dir}, Live: p}}
	round := func(f *Feed) (int64, []string) {
		var said []string
		n := allocated(func() { said = f.Round(t.Context(), agents) })
		return n, said
	}
	if _, said := round(worker()); len(said) > 0 {
		t.Fatalf("the first read said %v", said)
	}
	toolTurns(t, p, next, 1<<10)
	rows.down.Store(true)
	f := worker()
	n, said := round(f)
	if len(said) != 1 || !strings.Contains(said[0], "Engine did not answer") {
		t.Errorf("the round with the door down says %q, want one line naming the Engine", said)
	}
	if !raceOn && n > size {
		t.Errorf("the round with the door down allocated %d MB for a %d MB file: it read it", n>>20, size>>20)
	}
	rows.down.Store(false)
	n, said = round(f)
	if len(said) > 0 {
		t.Errorf("the round with the door up says %q", said)
	}
	if !raceOn && n > 1<<20 {
		t.Errorf("the round with the door up allocated %d KB for 1 KB gained, want under 1 MB: the file was read from its start", n>>10)
	}
}
