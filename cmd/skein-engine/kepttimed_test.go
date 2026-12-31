//go:build cgo

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// timedReads are the reads of a fleet a round asks with a time that moves.
type timedReads interface {
	LedgerAfter(ctx context.Context, machine string, after uint64, w io.Writer) error
	LastHooks(ctx context.Context, q spec.LastHooksAsk) ([]spec.LastHook, error)
	EventPage(ctx context.Context, project, kind string, from, to time.Time, after *spec.EventCursor) ([]spec.SpoolEvent, bool, error)
	EventsHeld(ctx context.Context, project, kind string, from, to time.Time, after spec.EventCursor) (int, error)
	EventsOfKind(ctx context.Context, project, kind string, from, to time.Time) ([]spec.SpoolEvent, error)
}

// ledgerPast is the lines of box's chain past seq after.
func ledgerPast(t *testing.T, db timedReads, after uint64) string {
	t.Helper()
	var b bytes.Buffer
	if err := db.LedgerAfter(t.Context(), "box", after, &b); err != nil {
		t.Error(err)
	}
	return b.String()
}

// hookAnswers is what db answers about the fleet's events in the hour up to
// now, as a round asks it: each session's last hook event, the rows past the
// cursor last and how many there are up to it, and the events of a kind.
func hookAnswers(t *testing.T, db timedReads, now, counted time.Time, last spec.EventCursor) (out []any) {
	t.Helper()
	ctx, from := t.Context(), now.Add(-time.Hour)
	say := func(v ...any) { out = append(out, v) }
	say(db.LastHooks(ctx, spec.LastHooksAsk{Project: "acme", Kinds: []string{spec.SpoolSessionStart, "turn_end"}, Turns: []string{"turn_end"}, From: from, To: now}))
	rows, more, err := db.EventPage(ctx, "acme", "", from, now, &last)
	say(len(rows), more, err)
	for _, e := range rows {
		say(e.ID)
	}
	say(db.EventsHeld(ctx, "acme", "", counted, now, last))
	of, err := db.EventsOfKind(ctx, "acme", "forge.call", from, now)
	say(len(of), err)
	for _, e := range of {
		say(e.ID)
	}
	return out
}

// moves are what must be seen at once: a write's commit is told of before its
// caller is answered, a restore and a reconnect let go of everything.
func (a *asked) moves(write func() error) []struct {
	what string
	do   func() error
} {
	reopened := func() error { a.db.Reopen(); return nil }
	return []struct {
		what string
		do   func() error
	}{{"a write", write}, {"a restore", reopened}, {"a reconnect", reopened}}
}

// The end of the ledger is asked for once however far into it a round reads,
// and again after a restore and a reconnect. A line recorded is added to it.
//
// What it costs when this fails: every round asks skein-database for the
// lines it has just read, or a line recorded is not acted on.
func TestTheLedgersEndIsAskedForOnceAMove(t *testing.T) {
	t.Parallel()
	a := askedFleet(t)
	record := func() error {
		return a.db.RecordLine(t.Context(), "acme", []byte(`{"project":"acme","machine":"box","action":"watch","at":"2026-01-03T03:04:05Z"}`))
	}
	for range 4 {
		if err := record(); err != nil {
			t.Fatal(err)
		}
	}
	ledgerPast(t, a.db, 2)
	for _, m := range a.moves(record) {
		want := []string{"LedgerAfter"}
		if m.what == "a write" {
			want = nil
		}
		if err := m.do(); err != nil {
			t.Fatal(err)
		}
		a.sent()
		for _, after := range []uint64{2, 3, 4, 2, 9} {
			if got, want := ledgerPast(t, a.db, after), ledgerPast(t, a.store, after); got != want {
				t.Errorf("after %s, past %d: held %q\nstored %q", m.what, after, got, want)
			}
		}
		if sent := a.sent(); !slices.Equal(sent, want) {
			t.Errorf("after %s it asked %v, want %v", m.what, sent, want)
		}
	}
	if got := strings.Count(ledgerPast(t, a.db, 1), "\n"); got != 4 {
		t.Errorf("past the first line %d lines, want 4: what is held from a later one does not hold it", got)
	}
}

// Round after round with nothing new, the hook events are not asked for, though
// each round's hour ends later than the one before; and they are again
// after an event, a restore and a reconnect, and once one leaves the hour.
//
// What it costs when this fails: a fleet at rest asks skein-database four
// times a round, or a turn that ended is read as one still working.
func TestTheHookEventsAreAskedForOnceAMove(t *testing.T) {
	t.Parallel()
	a := askedFleet(t)
	now := time.Now().UTC().Truncate(time.Microsecond)
	put := func(id, kind string, at time.Time) error {
		return a.db.PutEvent(t.Context(), spec.SpoolEvent{ID: id, Project: "acme", Agent: "builder-1", Session: "s-1", Machine: "box",
			Kind: kind, Src: "hook", TS: at}, nil)
	}
	old, last := now.Add(-time.Hour+time.Minute), spec.EventCursor{At: now.Add(-time.Minute), ID: "e-2"}
	for _, err := range []error{
		put("e-0", spec.SpoolSessionStart, old), put("e-1", "forge.call", old.Add(time.Second)), put("e-2", "turn_end", last.At),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}
	counted := now.Add(-time.Hour)
	round := func(what string, now time.Time) []string {
		t.Helper()
		a.sent()
		if got, want := hookAnswers(t, a.db, now, counted, last), hookAnswers(t, a.store, now, counted, last); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: held %+v\nstored %+v", what, got, want)
		}
		return a.sent()
	}
	n := 2
	all := []string{"LastHooks", "EventPage", "EventsHeld", "EventsOfKind"}
	for _, m := range a.moves(func() error { n++; return put(fmt.Sprintf("e-%d", n), "turn_end", now.Add(-time.Second)) }) {
		if err := m.do(); err != nil {
			t.Fatal(err)
		}
		for i, want := range [][]string{all, {"EventsHeld"}, nil, nil} {
			sent := round(m.what, now.Add(time.Duration(i)*time.Second))
			if !slices.Equal(sent, want) {
				t.Errorf("after %s, round %d asked %v, want %v", m.what, i+1, sent, want)
			}
			if i == 0 { // the round has read the rows past its cursor, and counts from the last of them
				last = spec.EventCursor{At: now.Add(-time.Second), ID: "e-3"}
			}
		}
		last = spec.EventCursor{At: now.Add(-time.Minute), ID: "e-2"}
	}
	// the hour has left e-0 and e-1 behind
	round("an hour that starts later", now.Add(2*time.Minute))
}

// An event stamped after the moment a round asks about, and in the database
// already, is seen by the next round whose moment is past it, with no other
// event to drop what is held; the round before it is answered up to its own.
//
// What it costs when this fails: the last turn's end of a fleet gone quiet is
// never seen, and its agent reads as working until some other event comes.
func TestAnEventStampedAfterARoundsMomentIsSeenByTheNext(t *testing.T) {
	t.Parallel()
	now := time.Now().UTC().Truncate(time.Microsecond)
	working := spec.LastHook{Session: "s-1", Agent: "builder-1", Kind: spec.SpoolToolBefore, At: now.Add(-time.Minute)}
	ended := spec.LastHook{Session: "s-1", Agent: "builder-1", Kind: spec.SpoolTurnEnd, At: now.Add(3 * time.Second)}
	asks := 0
	db := wired(t, isolate.TempDir(t), t.Logf, func(m spec.DatabaseMessage) (spec.DatabaseAnswer, error) {
		asks++
		var q spec.LastHooksAsk
		if err := spec.ReadDatabaseValue(m.Args[0], &q); err != nil {
			return spec.DatabaseAnswer{}, err
		}
		last := working
		if !q.To.Before(ended.At) { // the rows up to To, as they are read once the ask is late
			last = ended
		}
		raw, err := spec.WriteDatabaseValue([]spec.LastHook{last})
		return spec.DatabaseAnswer{Results: []json.RawMessage{raw}}, err
	}).asFleet()
	ends(t, db.database)
	for i, want := range []spec.LastHook{working, ended, ended} {
		to := now.Add(time.Duration(i) * 5 * time.Second)
		got, err := db.LastHooks(t.Context(), spec.LastHooksAsk{Project: "acme", Kinds: []string{spec.SpoolToolBefore, spec.SpoolTurnEnd}, From: now.Add(-time.Hour), To: to})
		if err != nil || !reflect.DeepEqual(got, []spec.LastHook{want}) {
			t.Errorf("round %d, up to %s: %+v (%v), want %+v", i+1, to, got, err, want)
		}
	}
	if asks != 2 {
		t.Errorf("three rounds asked %d times, want the read held and the one that ends before its last event", asks)
	}
}

// The job runs of the last minutes are asked for once, though each round's
// minutes start later, and again after a run is kept, a restore and a
// reconnect, and where an ask reaches further back.
//
// What it costs when this fails: every round asks skein-database for the
// same runs, or a run that ended badly under load is not seen.
func TestTheJobRunsAreAskedForOnceAMove(t *testing.T) {
	t.Parallel()
	a := askedMachine(t)
	m := a.machine
	now, slot := time.Now().UTC().Truncate(time.Microsecond), 0
	keep := func() error {
		at := now.Add(-time.Duration(10-slot) * time.Minute)
		slot++
		return m.KeepJobRun(t.Context(), spec.JobRun{Machine: "box", Job: "tests", Slot: slot, QueuedAt: at, StartedAt: at, Command: "true"}, time.Time{})
	}
	for range 2 {
		if err := keep(); err != nil {
			t.Fatal(err)
		}
	}
	since := now.Add(-15 * time.Minute)
	for what, do := range map[string]func() error{
		"a write": keep, "a restore or a reconnect": func() error { m.Reopen(); return nil },
	} {
		if err := do(); err != nil {
			t.Fatal(err)
		}
		a.sent()
		for i := range 8 { // the last of them leaves the first run behind
			ask := spec.JobRunsAsk{Machine: "box", Since: since.Add(time.Duration(i) * time.Minute)}
			got, err := m.JobRuns(t.Context(), ask)
			want, werr := a.store.JobRuns(t.Context(), ask)
			if err != nil || werr != nil || !reflect.DeepEqual(got, want) {
				t.Errorf("after %s, since %s: held %+v (%v)\nstored %+v (%v)", what, ask.Since, got, err, want, werr)
			}
		}
		if sent := a.sent(); !slices.Equal(sent, []string{"JobRuns"}) {
			t.Errorf("after %s it asked %v, want the runs once", what, sent)
		}
	}
	_, err := m.JobRuns(t.Context(), spec.JobRunsAsk{Machine: "box", Since: since.Add(-time.Hour)})
	if sent := a.sent(); err != nil || len(sent) != 1 {
		t.Errorf("an ask that reaches further back asked %v (%v), want the runs", sent, err)
	}
}
