//go:build cgo

package store

import (
	"fmt"
	"math/rand/v2"
	"reflect"
	"runtime"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// kindStream is a made-up fleet's events of the kept kinds and others,
// from seed, over the last 30 hours: some at one time, some with data, a
// few of another fleet.
func kindStream(seed uint64, now time.Time) []spec.SpoolEvent {
	r := rand.New(rand.NewPCG(seed, seed^0x5012)) //nolint:gosec // a made-up stream, the same for a seed
	kinds := append([]string{"turn.end", "tool.after"}, keptKinds...)
	tie := now.Add(-2 * time.Hour)
	var out []spec.SpoolEvent
	for i := range 150 {
		e := spec.SpoolEvent{ID: fmt.Sprintf("k%03d", i), Project: "acme", Src: "hook", Kind: kinds[r.IntN(len(kinds))],
			Agent: fmt.Sprintf("builder-%d", r.IntN(4)), Session: fmt.Sprintf("s%d", r.IntN(6)), Machine: "box",
			TS: now.Add(-time.Duration(r.Int64N(int64(30 * time.Hour))))}
		switch r.IntN(8) {
		case 0:
			e.TS = tie
		case 1:
			e.Project = "tidy"
		case 2:
			e.Src, e.Native = "forge", "gh api"
		}
		if r.IntN(2) == 0 {
			e.Data = map[string]any{"rule": "gate", "outcome": "deny", "n": r.IntN(9), "why": fmt.Sprint("call ", i)}
		}
		out = append(out, e)
	}
	return out
}

// kindAsks are the reads of the kept kinds status and a send make at now:
// talk's turns over its longest focus, today's refusals and the last hour's
// forge calls.
func kindAsks(now time.Time) []struct {
	kind     string
	from, to time.Time
} {
	return []struct {
		kind     string
		from, to time.Time
	}{
		{"turn.start", now.Add(-8 * time.Hour), now},
		{"guard.decision", now.UTC().Truncate(24 * time.Hour), now},
		{"forge.call", now.Add(-time.Hour), now},
		{"guard.decision", now.Add(-24 * time.Hour), now.Add(-time.Hour)},
	}
}

// sameEvents is whether a and b are the same events, their times compared
// as times.
func sameEvents(a, b []spec.SpoolEvent) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		x, y := a[i], b[i]
		x.TS, y.TS = x.TS.UTC(), y.TS.UTC()
		if !reflect.DeepEqual(x, y) {
			return false
		}
	}
	return true
}

// keptMatchRows fails t unless each of kindAsks, its pages and the count a
// page's reader checks are what the rows give.
func keptMatchRows(t *testing.T, w *Writer, now time.Time, when string) {
	t.Helper()
	for i, q := range kindAsks(now) {
		got, err := w.EventsOfKind(t.Context(), "acme", q.kind, q.from, q.to)
		if err != nil {
			t.Fatal(err)
		}
		fresh, err := pagesOf(t.Context(), w.rowPage, "acme", q.kind, q.from, q.to)
		if err != nil {
			t.Fatal(err)
		}
		if !sameEvents(got, fresh) {
			t.Errorf("%s, ask %d (%s):\nkept  %+v\nfresh %+v", when, i, q.kind, got, fresh)
		}
		if len(fresh) < 2 {
			continue
		}
		after := spec.EventCursor{At: fresh[len(fresh)/2].TS, ID: fresh[len(fresh)/2].ID}
		page, _, err := w.EventPage(t.Context(), "acme", q.kind, q.from, q.to, &after)
		if err != nil {
			t.Fatal(err)
		}
		if !sameEvents(page, fresh[len(fresh)/2+1:]) {
			t.Errorf("%s, ask %d: the page after the middle is %+v, want %+v", when, i, page, fresh[len(fresh)/2+1:])
		}
		if n, err := w.EventsHeld(t.Context(), "acme", q.kind, q.from, q.to, after); err != nil || n != len(fresh)/2+1 {
			t.Errorf("%s, ask %d: %d held to the middle (%v), want %d", when, i, n, err, len(fresh)/2+1)
		}
	}
}

// The events of the kinds a command reads each time are kept by the writer
// as they are written, given in any order and any number of times, and
// read as the rows give them, page by page: whether the rows were read in
// before the events came, while they came or after, and read in again
// alone.
//
// What it costs when this fails: status shows a refusal twice or misses
// one, a focus reads as lapsed, or a forge call's spend is counted twice,
// because an event came late or twice.
func TestTheKeptKindsAreTheRowsRead(t *testing.T) {
	t.Parallel()
	now := time.Now()
	for seed := range uint64(6) {
		t.Run(fmt.Sprint("seed ", seed), func(t *testing.T) {
			t.Parallel()
			events := given(seed, kindStream(seed, now))
			w := fleetWriter(t)
			switch seed % 3 {
			case 0:
				keptMatchRows(t, w, now, "before any event")
			case 1:
				putAll(t, w, events[:len(events)/2])
				keptMatchRows(t, w, now, "halfway")
			}
			putAll(t, w, events)
			keptMatchRows(t, w, now, "after every event")
			w.kinds = kindsState{}
			keptMatchRows(t, w, now, "read in again")
		})
	}
}

// Once a fleet's rows are read in, the reads status and a send make of its
// events touch no row of the events table: its kept kinds, each session's
// last hook events, and a status ask whose moment is a few seconds behind
// an event the hook stamped later. An ask past what is kept, a moment in
// the past, still reads the rows.
//
// What it costs when this fails: every status and every send scans the
// fleet's events, which is most of a round's cost on a fleet of months.
func TestStatusReadsNoEventRowOnceReadIn(t *testing.T) {
	t.Parallel()
	now := time.Now()
	w := fleetWriter(t)
	putAll(t, w, given(4, kindStream(4, now)))
	putAll(t, w, given(5, hookStream(5, now)))
	// An ask's moment is taken as it is made, as status takes it: one taken
	// at the test's start is past askedNow once a loaded machine is slow.
	ask := func() {
		t.Helper()
		asked := time.Now()
		for _, q := range kindAsks(asked) {
			if _, err := w.EventsOfKind(t.Context(), "acme", q.kind, q.from, q.to); err != nil {
				t.Fatal(err)
			}
			if _, err := w.EventsHeld(t.Context(), "acme", q.kind, q.from, q.to, spec.EventCursor{At: asked}); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := w.LastHooks(t.Context(), hookAsks(asked)[0]); err != nil {
			t.Fatal(err)
		}
	}
	ask()
	// the hook's clock runs ahead of the asker's
	put(t, w, spec.SpoolEvent{ID: "ahead", Project: "acme", Src: "hook", Kind: "turn.end", Session: "s1", Agent: "builder-1", TS: time.Now().Add(3 * time.Second)})
	w.kinds.eventReads.Store(0)
	ask()
	if n := w.kinds.eventReads.Load(); n != 0 {
		t.Errorf("status's reads once read in read the events table %d times, want 0", n)
	}
	status := hookAsks(time.Now())[0]
	got, err := w.LastHooks(t.Context(), status)
	if err != nil {
		t.Fatal(err)
	}
	later := status
	later.To = status.To.Add(5 * time.Second)
	if fresh, err := w.readLastHooks(t.Context(), later); err != nil || !sameHooks(got, fresh) {
		t.Errorf("a status ask a few seconds behind the hook's clock: %+v, want the rows' %+v (%v)", got, fresh, err)
	}
	past := spec.LastHooksAsk{Project: "acme", Kinds: statusKinds, From: now.Add(-24 * time.Hour), To: now.Add(-time.Hour)}
	w.kinds.eventReads.Store(0)
	if _, err := w.LastHooks(t.Context(), past); err != nil {
		t.Fatal(err)
	}
	if _, err := w.EventsOfKind(t.Context(), "acme", "guard.decision", now.Add(-30*time.Hour), now); err != nil {
		t.Fatal(err)
	}
	if n := w.kinds.eventReads.Load(); n != 2 {
		t.Errorf("a past moment and a read past the reach read the events table %d times, want 2", n)
	}
}

// BenchmarkKeptKindsSize is what the kept events of a fleet take: 5,000
// guard decisions, 2,000 turns and 500 forge calls in a day, each with a
// row's data, in bytes of heap an event.
func BenchmarkKeptKindsSize(b *testing.B) {
	now := time.Now()
	for b.Loop() {
		var before, after runtime.MemStats
		runtime.GC()
		runtime.ReadMemStats(&before)
		k := &kindsState{}
		n := 0
		for kind, count := range map[string]int{"guard.decision": 5000, "turn.start": 2000, "forge.call": 500} {
			for i := range count {
				k.given(spec.SpoolEvent{ID: fmt.Sprintf("%s-%d", kind, i), Project: "acme", Src: "hook", Kind: kind,
					Agent: fmt.Sprintf("builder-%d", i%30), Session: fmt.Sprintf("0b8c2f6e-4d1a-4c3e-9f7a-%012d", i%60),
					Machine: "box", TS: now.Add(-time.Duration(i) * 10 * time.Second),
					Data: map[string]any{"rule": "gate", "outcome": "deny", "call": "Bash go test ./internal/database/store/", "why": "a push to main"}})
				n++
			}
		}
		runtime.GC()
		runtime.ReadMemStats(&after)
		b.ReportMetric(float64(after.HeapAlloc-before.HeapAlloc)/float64(n), "B/event")
		runtime.KeepAlive(k)
	}
}
