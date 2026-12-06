package transcript

import (
	"bytes"
	"os"
	"reflect"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/fact"
)

// FuzzFeed: whatever a transcript holds, torn, retyped or hostile, the
// parser reads it in any chunks without panicking, keeps within its
// bounds, and reads the same file the same way whole or cut in two.
func FuzzFeed(f *testing.F) {
	hub, err := os.ReadFile("testdata/hub.jsonl")
	if err != nil {
		f.Fatal(err)
	}
	f.Add(hub, 100)
	f.Add([]byte(`{"type":"assistant","timestamp":"x","message":{"content":[{"type":"tool_use","id":1}]}}`+"\n"+`{"type":"user"`), 3)
	f.Add([]byte("\n\n\x00\xff{}\n[]\nnull\n"), 1)
	f.Fuzz(func(t *testing.T, b []byte, at int) {
		whole := NewParser("x")
		if err := whole.Feed(bytes.NewReader(b)); err != nil {
			t.Fatal(err)
		}
		if at < 0 {
			at = -at
		}
		at %= len(b) + 1
		parts := NewParser("x")
		_ = parts.Feed(bytes.NewReader(b[:at]))
		_ = parts.Feed(bytes.NewReader(b[at:]))
		w, p := whole.File(), parts.File()
		if w.Lines != p.Lines || len(w.Steps) != len(p.Steps) || len(w.Sent) != len(p.Sent) || len(w.Received) != len(p.Received) {
			t.Fatalf("whole %d lines %d steps, in two %d lines %d steps", w.Lines, len(w.Steps), p.Lines, len(p.Steps))
		}
		if len(w.Steps) > MaxSteps || len(w.Sent) > MaxMessages || len(w.Received) > MaxMessages || len(w.Minutes) > MaxKeys {
			t.Fatalf("past a bound: %d steps, %d sent, %d minutes", len(w.Steps), len(w.Sent), len(w.Minutes))
		}
		for _, s := range w.Steps {
			if len(s.Target) > MaxTarget+4 {
				t.Fatalf("a %d-byte target", len(s.Target))
			}
		}
		_, _ = w.Context(time.Now())
	})
}

// An index at MaxKeys takes no more and counts what it could not hold.
func TestAnIndexAtItsBoundCountsWhatItDrops(t *testing.T) {
	p := NewParser("x")
	for i := range MaxKeys + 3 {
		p.minute(time.Unix(int64(i)*60, 0))
	}
	if f := p.File(); len(f.Minutes) != MaxKeys || f.Dropped != 3 {
		t.Errorf("%d minutes, %d dropped", len(f.Minutes), f.Dropped)
	}
}

// FuzzTail: whatever a transcript holds, read from its end back in chunks
// of any size, ReadTail does not panic, and when it says it is done it
// finds a last time, a context and a mode where the whole parse finds them.
// Values may differ where a hostile file's times run backwards.
func FuzzTail(f *testing.F) {
	hub, err := os.ReadFile("testdata/hub.jsonl")
	if err != nil {
		f.Fatal(err)
	}
	f.Add(hub, int64(100))
	f.Add([]byte(`{"type":"assistant","timestamp":"2026-10-21T12:00:00Z","message":{"usage":{"input_tokens":1}}}`+"\n"+`{"type":"user"`), int64(3))
	f.Add([]byte("\n\n\x00\xff{}\n[]\nnull\n"), int64(1))
	f.Fuzz(func(t *testing.T, b []byte, chunk int64) {
		if chunk <= 0 {
			chunk = 1 - chunk%TailChunk
		}
		// no smaller than a line over 64, as TailChunk is to MaxLine: each
		// fill copies what is held of a line, so a 1-byte chunk under a
		// long line fuzzes the copy, not the reader
		chunk = max(chunk%TailChunk+1, int64(len(b))/64+1)
		got, err := tailFrom(bytes.NewReader(b), int64(len(b)), true, chunk)
		if err != nil {
			t.Fatal(err)
		}
		if got.Read > int64(len(b)) || len(got.Mode) > 64 {
			t.Fatalf("read %d of %d bytes, a %d-byte mode", got.Read, len(b), len(got.Mode))
		}
		p := NewParser("x")
		_ = p.Feed(bytes.NewReader(b)) //nolint:errcheck // a bytes.Reader does not fail
		w := p.File()
		if !got.Done || w.Dropped > 0 {
			return
		}
		_, has := w.Context(time.Date(9999, 12, 31, 23, 59, 0, 0, time.UTC))
		if got.Last.IsZero() != w.Last.IsZero() || got.HasContext != has || (got.Mode == "") != (w.Mode == "") {
			t.Fatalf("tail %+v, whole last %v context %v mode %q", got, w.Last, has, w.Mode)
		}
	})
}

// FuzzResume: whatever the index holds for a transcript, torn or written
// by no parser, and whatever the file now holds where its texts were,
// Resume refuses it or gives a parser that reads on without
// panicking and keeps within its bounds, as the index's reader needs.
func FuzzResume(f *testing.F) {
	hub, err := os.ReadFile("testdata/hub.jsonl")
	if err != nil {
		f.Fatal(err)
	}
	p := NewParser("x")
	_ = p.Feed(bytes.NewReader(hub[:len(hub)/2])) //nolint:errcheck // a bytes.Reader does not fail
	state, at, err := p.Checkpoint()
	if err != nil {
		f.Fatal(err)
	}
	f.Add(state, hub[:at])
	f.Add([]byte(`{"Version":6,"C":{"SeenAt":-3}}`), hub)
	f.Add([]byte(`{"Version":6,"C":{"Open":[{"ID":"a","MCP":{"Hour":1,"Server":"s","Tool":"t"}}],"Seen":[{"ID":"m","Minute":-9,"Out":4}]}}`), hub)
	f.Add([]byte(`{"Version":6,"C":{"LastText":{"At":-5,"N":9,"Key":"ab"}}}`), hub)
	f.Add([]byte(`{"Version":6,"C":{"E":{"Open":[{"ID":"a"}],"Calls":[{"ID":"m"}]}}}`), hub)
	f.Fuzz(func(t *testing.T, state, more []byte) {
		// more is both the file the texts are read from, to its end, and
		// what is fed after
		q, err := Resume(bytes.NewReader(more), "x", state, int64(len(more)), fact.Past{})
		if err != nil {
			return
		}
		_ = q.Feed(bytes.NewReader(more)) //nolint:errcheck // a bytes.Reader does not fail
		w := q.File()
		if len(w.Steps) > MaxSteps+len(state) || len(w.Sent) > MaxMessages+len(state) {
			t.Fatalf("past a bound: %d steps, %d sent", len(w.Steps), len(w.Sent))
		}
		_, _, _ = q.Checkpoint()
		_, _ = w.Context(time.Now())
	})
}

// FuzzFacts: whatever a transcript holds and wherever a
// parser stops in it, a parser resumed from its checkpoint emits, once the
// index folds them, the facts one parser reading the whole emits.
func FuzzFacts(f *testing.F) {
	for _, name := range []string{"testdata/hub.jsonl", "testdata/facts.jsonl", "testdata/facts/subagents/agent-a1.jsonl", "testdata/endpoint.jsonl"} {
		b, err := os.ReadFile(name)
		if err != nil {
			f.Fatal(err)
		}
		f.Add(b, uint(len(b)/2))
	}
	f.Fuzz(func(t *testing.T, b []byte, at uint) {
		n := int(at % uint(len(b)+1))
		want := fold(emitted(b))
		head, tail := split(t, b, n)
		if got := fold(head, tail); !reflect.DeepEqual(got, want) {
			t.Fatalf("resumed at %d of %d:\n got %+v\nwant %+v", n, len(b), got, want)
		}
	})
}
