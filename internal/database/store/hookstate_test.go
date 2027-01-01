//go:build cgo

package store

import (
	"fmt"
	"math/rand/v2"
	"reflect"
	"runtime"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// The kinds a status read asks about, as the observer names them
// (domain/state/contract), and two the hook sends that it does not.
var (
	statusKinds = []string{"session.start", "session.end", "turn.start", "turn.end", "turn.error", "attention"} //nolint:gochecknoglobals // a table, read only
	statusAfter = []string{"tool.before", "tool.after", "tool.failed"}                                          //nolint:gochecknoglobals // a table, read only
	statusTurns = []string{"session.start", "turn.start", "turn.end", "turn.error"}                             //nolint:gochecknoglobals // a table, read only
	otherKinds  = []string{"prompt", "notification"}                                                            //nolint:gochecknoglobals // a table, read only
)

// hookStream is a made-up fleet's hook events, from seed: sessions of one
// agent each, the kinds a status read asks about and others, at times within
// the last hours to the nanosecond, some at one time, some with the data a
// row's read takes, and a few the read leaves out (another source, another
// fleet, no session, older than the state reaches).
func hookStream(seed uint64, now time.Time) []spec.SpoolEvent {
	r := rand.New(rand.NewPCG(seed, seed^0x5012)) //nolint:gosec // a made-up stream, the same for a seed
	kinds := append(append(append([]string{}, statusKinds...), statusAfter...), otherKinds...)
	ties := []time.Time{now.Add(-time.Hour), now.Add(-time.Minute)}
	var out []spec.SpoolEvent
	for i := range 150 {
		s := r.IntN(8)
		e := spec.SpoolEvent{
			ID: fmt.Sprintf("e%03d", i), Project: "acme", Src: "hook", Kind: kinds[r.IntN(len(kinds))],
			Session: fmt.Sprintf("s%d", s), Agent: fmt.Sprintf("builder-%d", s),
			TS: now.Add(-time.Duration(r.Int64N(int64(3 * time.Hour)))),
		}
		switch r.IntN(20) {
		case 0:
			e.TS = ties[r.IntN(len(ties))]
		case 1:
			e.Src = "forge"
		case 2:
			e.Project = "tidy"
		case 3:
			e.Session = ""
		case 4:
			e.TS = now.Add(-hookReach - time.Duration(r.Int64N(int64(48*time.Hour))))
		}
		if r.IntN(6) == 0 {
			e.Agent = "" // an event its hook could not bind to an agent
		}
		switch r.IntN(4) {
		case 0:
			e.Data = map[string]any{"why": "question", "call": fmt.Sprintf("Bash %d", i)}
		case 1:
			e.Data = map[string]any{"background_tasks": r.IntN(3), "other": "kept"}
		}
		if s == 7 {
			e.Agent = "" // every event of this session names none
		}
		out = append(out, e)
	}
	// a session whose last tool event and last turn's end name no agent: its
	// agent is the one its earlier tool event named
	for i, e := range []spec.SpoolEvent{
		{Kind: "tool.after", Agent: "builder-8", TS: now.Add(-2 * time.Hour)},
		{Kind: "tool.before", Agent: "", TS: now.Add(-time.Hour)},
		{Kind: "turn.end", Agent: "", TS: now.Add(-90 * time.Minute)},
	} {
		e.ID, e.Project, e.Src, e.Session = fmt.Sprintf("n%d", i), "acme", "hook", "s8"
		out = append(out, e)
	}
	return out
}

// given is stream in an order of seed's, each event put one to three times,
// as hooks send again and unsent files come in late.
func given(seed uint64, stream []spec.SpoolEvent) []spec.SpoolEvent {
	r := rand.New(rand.NewPCG(seed, seed^0x4923)) //nolint:gosec // a made-up order, the same for a seed
	var out []spec.SpoolEvent
	for _, e := range stream {
		for range 1 + r.IntN(3) {
			out = append(out, e)
		}
	}
	r.Shuffle(len(out), func(i, j int) { out[i], out[j] = out[j], out[i] })
	return out
}

// hookAsks are the asks a status read and a round make of acme, one session
// narrowed, and kinds other than theirs.
func hookAsks(now time.Time) []spec.LastHooksAsk {
	status := spec.LastHooksAsk{Project: "acme", Kinds: statusKinds, After: statusAfter, Turns: statusTurns,
		From: now.Add(-24 * time.Hour), To: now}
	narrowed := status
	narrowed.Sessions = []string{"s2", "s7", "s8", "s9"}
	recent := status
	recent.From = now.Add(-90 * time.Minute)
	other := spec.LastHooksAsk{Project: "acme", Kinds: []string{"turn.end", "prompt"}, After: []string{"tool.after"},
		From: now.Add(-7 * 24 * time.Hour), To: now.Add(time.Hour)}
	return []spec.LastHooksAsk{status, narrowed, recent, other}
}

// sameHooks is whether a and b say the same, their times compared as times.
func sameHooks(a, b []spec.LastHook) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		x, y := a[i], b[i]
		x.At, y.At, x.Tool, y.Tool, x.TurnAt, y.TurnAt = x.At.UTC(), y.At.UTC(), x.Tool.UTC(), y.Tool.UTC(), x.TurnAt.UTC(), y.TurnAt.UTC()
		if !reflect.DeepEqual(x, y) {
			return false
		}
	}
	return true
}

// The hook state the writer keeps, given a fleet's events in any order and
// any number of times, answers each read as the rows do, a read made fresh:
// whether the state was read from the rows before the events came, while
// they came or after, and whether it is read again from the rows alone.
// These asks are answered from the state, not from the rows.
//
// What it costs when this fails: status and the round read an agent as
// busy, idle or waiting from an event that is not its latest, because a
// hook's event came twice, late or out of order.
func TestTheKeptHookStateIsAFreshRead(t *testing.T) {
	t.Parallel()
	now := time.Now()
	for seed := range uint64(6) {
		t.Run(fmt.Sprint("seed ", seed), func(t *testing.T) {
			t.Parallel()
			keptIsFresh(t, seed, now)
		})
	}
}

// keptIsFresh is TestTheKeptHookStateIsAFreshRead for one seed's stream:
// the rows read into the state before any event, halfway or after them all.
func keptIsFresh(t *testing.T, seed uint64, now time.Time) {
	t.Helper()
	events := given(seed, hookStream(seed, now))
	w := fleetWriter(t)
	switch seed % 3 {
	case 0:
		keptMatchesRows(t, w, now, "before any event", false)
	case 1:
		putAll(t, w, events[:len(events)/2])
		keptMatchesRows(t, w, now, "halfway", true)
	}
	putAll(t, w, events)
	keptMatchesRows(t, w, now, "after every event", true)
	w.hooks = hookState{}
	keptMatchesRows(t, w, now, "read again from the rows", true)
}

// keptMatchesRows fails t unless each of hookAsks is answered from w's kept
// state as the rows answer it, with rows to compare where rows.
func keptMatchesRows(t *testing.T, w *Writer, now time.Time, when string, rows bool) {
	t.Helper()
	for i, q := range hookAsks(now) {
		kept, ok, err := w.keptHooks(t.Context(), q)
		if err != nil || !ok {
			t.Fatalf("%s, ask %d: kept %v %v, want an answer from the state", when, i, ok, err)
		}
		fresh, err := w.readLastHooks(t.Context(), q)
		if err != nil {
			t.Fatal(err)
		}
		if rows && len(fresh) == 0 {
			t.Fatalf("%s, ask %d: the rows hold nothing to compare", when, i)
		}
		if !sameHooks(kept, fresh) {
			t.Errorf("%s, ask %d:\nkept  %+v\nfresh %+v", when, i, kept, fresh)
		}
	}
}

// putAll writes events into w's events in their order, a few to a
// transaction and the odd one alone, as the writer takes a hook's events
// and the unsent files'.
func putAll(t *testing.T, w *Writer, events []spec.SpoolEvent) {
	t.Helper()
	for len(events) > 0 {
		n := min(len(events), 1+len(events)%9)
		if n == 1 {
			put(t, w, events[0])
		} else {
			puts := make([]spec.EventPut, 0, n)
			for _, e := range events[:n] {
				puts = append(puts, spec.EventPut{Event: e})
			}
			if err := w.PutEvents(t.Context(), puts); err != nil {
				t.Fatal(err)
			}
		}
		events = events[n:]
	}
}

// put writes e into w's events.
func put(t *testing.T, w *Writer, e spec.SpoolEvent) {
	t.Helper()
	if err := w.PutEvent(t.Context(), e, nil); err != nil {
		t.Fatal(err)
	}
}

// An ask the kept state does not hold the whole of is read from the rows:
// one that reaches back past the state, and one about a moment before the
// fleet's latest event, as the view's past asks.
//
// What it costs when this fails: a past moment is shown with an event from
// after it, or an old session's last event is missing from a long read.
func TestAnAskTheKeptHookStateDoesNotHoldIsReadFromTheRows(t *testing.T) {
	t.Parallel()
	now := time.Now()
	w := fleetWriter(t)
	ctx := t.Context()
	for _, e := range hookStream(3, now) {
		put(t, w, e)
	}
	status := hookAsks(now)[0]
	past := status
	past.To = now.Add(-2 * time.Hour)
	long := status
	long.From = now.Add(-hookReach - 24*time.Hour)
	for name, q := range map[string]spec.LastHooksAsk{"a moment past": past, "past the state's reach": long} {
		if _, ok, err := w.keptHooks(ctx, q); err != nil || ok {
			t.Errorf("%s: kept %v %v, want it left to the rows", name, ok, err)
		}
		got, err := w.LastHooks(ctx, q)
		if err != nil {
			t.Fatal(err)
		}
		fresh, err := w.readLastHooks(ctx, q)
		if err != nil {
			t.Fatal(err)
		}
		if len(fresh) == 0 || !sameHooks(got, fresh) {
			t.Errorf("%s: %+v, want the rows' %+v", name, got, fresh)
		}
	}
}

// BenchmarkLastHooks is a status read of a fleet of 40 sessions with 20,000
// hook events, from the rows and from the kept state.
func BenchmarkLastHooks(b *testing.B) {
	now := time.Now()
	w, err := OpenFleetWriter(b.Context(), paths.Dirs{State: isolate.TempDir(b)}, "acme")
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() { _ = w.Close() })
	kinds := append(append([]string{}, statusKinds...), statusAfter...)
	puts := make([]spec.EventPut, 0, 20000)
	for i := range 20000 {
		puts = append(puts, spec.EventPut{Event: spec.SpoolEvent{ID: fmt.Sprintf("e%05d", i), Project: "acme", Src: "hook",
			Kind: kinds[i%len(kinds)], Session: fmt.Sprintf("s%d", i%40), Agent: fmt.Sprintf("builder-%d", i%40),
			TS: now.Add(-time.Duration(20000-i) * time.Second)}})
	}
	if err := w.PutEvents(b.Context(), puts); err != nil {
		b.Fatal(err)
	}
	q := hookAsks(now)[0]
	b.Run("rows", func(b *testing.B) {
		for b.Loop() {
			if _, err := w.readLastHooks(b.Context(), q); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("kept", func(b *testing.B) {
		for b.Loop() {
			if _, err := w.LastHooks(b.Context(), q); err != nil {
				b.Fatal(err)
			}
		}
	})
}

// A fleet's writer opened again, after a restart of the Engine or the
// close of an idle database, keeps nothing from before: its first ask
// reads the rows into the state, and the answer is the rows' for every ask,
// and stays so as events come after the reopen.
//
// What it costs when this fails: after a restart, status reads every agent
// from only the events since, and a session quiet since then has no state.
func TestAReopenedFleetSeedsItsHookStateFromTheRows(t *testing.T) {
	t.Parallel()
	now := time.Now()
	d := paths.Dirs{State: isolate.TempDir(t)}
	events := given(7, hookStream(7, now))
	w, err := OpenFleetWriter(t.Context(), d, "acme")
	if err != nil {
		t.Fatal(err)
	}
	putAll(t, w, events[:len(events)/2])
	keptMatchesRows(t, w, now, "before the close", true)
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	w, err = OpenFleetWriter(t.Context(), d, "acme")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = w.Close() })
	if w.hooks.fleets != nil {
		t.Fatal("a writer opened again holds hook state it was not given")
	}
	keptMatchesRows(t, w, now, "first ask after the reopen", true)
	putAll(t, w, events[len(events)/2:])
	keptMatchesRows(t, w, now, "after the rest came", true)
}

// BenchmarkKeptHookStateSize is what the kept state holds for a fleet of
// 1,000 sessions, each with an event of every kind the hook sends, in the
// bytes of heap it takes (B/session).
func BenchmarkKeptHookStateSize(b *testing.B) {
	kinds := append(append(append([]string{}, statusKinds...), statusAfter...), otherKinds...)
	at := time.Now()
	for b.Loop() {
		var before, after runtime.MemStats
		runtime.GC()
		runtime.ReadMemStats(&before)
		h := &hookState{}
		for s := range 1000 {
			for i, k := range kinds {
				h.given(spec.SpoolEvent{ID: fmt.Sprintf("e%d-%d", s, i), Project: "acme", Src: "hook", Kind: k,
					Session: fmt.Sprintf("0b8c2f6e-4d1a-4c3e-9f7a-%012d", s), Agent: fmt.Sprintf("builder-%d", s),
					TS: at.Add(time.Duration(i) * time.Second), Data: map[string]any{"why": "question", "call": "Bash go test ./..."}})
			}
		}
		runtime.GC()
		runtime.ReadMemStats(&after)
		b.ReportMetric(float64(after.HeapAlloc-before.HeapAlloc)/1000, "B/session")
		runtime.KeepAlive(h)
	}
}
