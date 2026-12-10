package factfeed

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"sync"
	"testing"
	"time"

	transcriptfact "github.com/birdtable/skein/internal/kernel/fact"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/spec/factfake"
)

// counted is a fact store that says how many facts each put carried.
type counted struct {
	*factfake.FactRows
	mu   sync.Mutex
	puts []int
}

func (r *counted) PutFacts(ctx context.Context, project string, notes []spec.FactNote, sweeps []spec.FactSweep) (spec.FactRound, error) {
	n := 0
	for _, note := range notes {
		n += note.Facts.Len()
	}
	r.mu.Lock()
	r.puts = append(r.puts, n)
	r.mu.Unlock()
	return r.FactRows.PutFacts(ctx, project, notes, sweeps)
}

// A read faster than its puts holds a bounded number of facts: past FlushAt
// waiting a flush starts at once, and past Behind times that the note waits
// on one, whatever the timer says, so no put carries more than that and one
// note. Every fact still reaches the record, once, in the order read.
//
// What it costs when this fails: a first read of a large fleet holds every
// fact it read until the timer, and a worker keeps hundreds of MB for its
// life after it.
func TestAReadFasterThanItsPutsHoldsABoundedNumberOfFacts(t *testing.T) {
	t.Parallel()
	rows := &counted{FactRows: &factfake.FactRows{}}
	who := sessions()
	f := New(t.Context(), Options{Rows: rows, Fleets: func() []string { return []string{"acme", "tidy"} }, Read: read(), Machine: "box",
		After: time.Hour, FlushAt: 4, Resolve: func(s string) (string, string, bool) {
			w, ok := who[s]
			return w[0], w[1], ok
		}})
	path := "/h/.claude/projects/a/s1.jsonl"
	id := file(path)
	var all transcriptfact.Facts
	for i := range int64(20) {
		facts := said("s1", i*50) // inside the 1200 bytes file names
		all = all.And(facts)
		f.Note(id, path, i*50, (i+1)*50, []byte("at"), facts)
	}
	if err := f.Close(t.Context()); err != nil {
		t.Fatal(err)
	}
	rows.mu.Lock()
	puts := rows.puts
	rows.mu.Unlock()
	if len(puts) < 3 {
		t.Errorf("20 notes of 3 facts went in %d puts %v with the timer an hour away: they waited for it", len(puts), puts)
	}
	for _, n := range puts {
		if n > Behind*4+3 {
			t.Errorf("a put carried %d facts, past %d waiting and one note's: %v", n, Behind*4+3, puts)
		}
	}
	held, ok, err := feeder(t, rows, PutCap, who).Resume(t.Context(), id)
	all.Sessions[0].Project, all.Sessions[0].Agent = "acme", "builder-2"
	if err != nil || !ok || held.Offset != 1000 {
		t.Fatalf("the file resumes at %d (%v, %v), want 1000", held.Offset, ok, err)
	}
	if want := transcriptfact.Fold(all, read().Steps, read().Messages); !reflect.DeepEqual(held.Past, want) {
		t.Errorf("the record's past is not every fact read, once:\n got %+v\nwant %+v", held.Past, want)
	}
}

// refusing is a fact store that fails every put with err, and says on put
// that one came.
type refusing struct {
	*factfake.FactRows
	err  error
	puts chan struct{}
}

func (r *refusing) PutFacts(ctx context.Context, project string, notes []spec.FactNote, sweeps []spec.FactSweep) (spec.FactRound, error) {
	r.puts <- struct{}{}
	return spec.FactRound{}, r.err
}

// A note a flush sent back, held after a put with no answer or kept after
// one that failed, waits for the timer: it is not what starts a flush at
// once, so the flush that sent it back arms the timer for FlushAfter.
//
// What it costs when this fails: a worker spins take and requeue for the
// whole of PutHold, or puts again at once into a failing record, at a core
// and gigabytes allocated a second (on the A/B run, 41 s of CPU and 19 GB in
// 40 s).
func TestANoteAFlushSentBackWaitsForTheTimer(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name string
		err  error
		puts int
	}{
		{"no answer", fmt.Errorf("the record gave no answer: %w", context.DeadlineExceeded), 1},
		{"refused", errors.New("the record is busy"), 2},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			rows := &refusing{FactRows: &factfake.FactRows{}, err: c.err, puts: make(chan struct{}, 1024)}
			now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
			who := sessions()
			f := New(t.Context(), Options{Rows: rows, Fleets: func() []string { return []string{"acme"} }, Read: read(), Machine: "box",
				After: time.Hour, FlushAt: 2, Now: func() time.Time { return now }, Resolve: func(s string) (string, string, bool) {
					w, ok := who[s]
					return w[0], w[1], ok
				}})
			path := "/h/.claude/projects/a/s1.jsonl"
			f.Note(file(path), path, 0, 50, []byte("at"), said("s1", 0)) // past FlushAt: flushed at once
			<-rows.puts
			_ = f.Flush(t.Context()) // after the timer's flush, which holds f.flush until it has armed again
			f.mu.Lock()
			atOnce, armed := f.now, f.timer != nil
			f.mu.Unlock()
			if atOnce || !armed || len(rows.puts)+1 != c.puts {
				t.Errorf("after a flush sent its note back: timer at once %v, armed %v, %d puts; want it armed for After and %d puts",
					atOnce, armed, len(rows.puts)+1, c.puts)
			}
		})
	}
}
