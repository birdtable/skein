package spool

import (
	"bytes"
	"compress/gzip"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/fact"
)

// memStore is the index as the reader sees it: an offset, a state, and the
// events noted, per day.
type memStore struct {
	held   map[[2]uint64]fact.Held
	events []fact.Event
	forge  []fact.ForgeCall
	notes  int
	err    error // a read of the index that fails
}

func newStore() *memStore { return &memStore{held: map[[2]uint64]fact.Held{}} }

// key is a FileID as the index finds it: by its device and inode alone.
func key(id fact.FileID) [2]uint64 { return [2]uint64{id.Dev, id.Ino} }

func (m *memStore) Resume(_ context.Context, id fact.FileID) (fact.Held, bool, error) {
	if m.err != nil {
		return fact.Held{}, false, m.err
	}
	h, ok := m.held[key(id)]
	return h, ok, nil
}

func (m *memStore) Note(id fact.FileID, _ string, from, to int64, state []byte, f fact.Facts) {
	if id.Kind != fact.SourceSpool || from != m.held[key(id)].Offset {
		panic(fmt.Sprintf("a note of kind %q from %d, held at %d", id.Kind, from, m.held[key(id)].Offset))
	}
	m.held[key(id)] = fact.Held{State: state, Offset: to}
	m.events = append(m.events, f.Events...)
	m.forge = append(m.forge, f.ForgeCalls...)
	m.notes++
}

var day0 = time.Date(2026, 10, 21, 9, 0, 0, 0, time.UTC)

// line is one spool line of kind for session at day0 plus n seconds.
func line(t *testing.T, kind, session string, n int, data map[string]any) []byte {
	t.Helper()
	b, err := Encode(Event{V: Version, ID: fmt.Sprint(n), TS: day0.Add(time.Duration(n) * time.Second), Project: "acme",
		Agent: "builder-2", Session: session, Kind: kind, Src: "hook", Data: data})
	if err != nil {
		t.Fatal(err)
	}
	return append(b, '\n')
}

func spoolDay(t *testing.T) []byte {
	t.Helper()
	var b bytes.Buffer
	b.Write(line(t, SessionStart, "s1", 0, nil))
	b.Write(line(t, TurnStart, "s1", 1, nil))
	b.Write(line(t, Attention, "s1", 2, map[string]any{"why": "permission"}))
	b.Write(line(t, ToolAfter, "s1", 3, nil))
	b.Write(line(t, TurnStart, "", 4, nil)) // no session: no event
	b.WriteString("not a line\n")
	b.WriteString(`{"v":9,"id":"x","ts":"2026-10-21T09:00:05Z","project":"acme","session":"s1","kind":"turn.end","src":"hook"}` + "\n")
	other := line(t, TurnEnd, "s1", 6, nil)
	b.Write(bytes.Replace(other, []byte(`"src":"hook"`), []byte(`"src":"skein"`), 1)) // not the hooks'
	b.Write(line(t, TurnEnd, "s1", 7, nil))
	return b.Bytes()
}

func write(t *testing.T, path string, b []byte) {
	t.Helper()
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
}

func fed(t *testing.T, s *memStore, dir string) {
	t.Helper()
	if err := Feed(context.Background(), s, dir, day0.Add(-24*time.Hour)); err != nil {
		t.Fatal(err)
	}
}

func kinds(es []fact.Event) []string {
	var out []string
	for _, e := range es {
		out = append(out, e.Kind+"/"+e.Detail)
	}
	return out
}

// Each of the hooks' own lines with a session is an event, an
// attention with its why; a line that does not parse, of a later schema,
// written by skein itself, or of no session, is none.
//
// What it costs when this fails: status reads an agent's state from a
// line the hooks never wrote, or misses the one they did.
func TestTheSpoolsHookLinesAreEvents(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "2026-10-21.jsonl"), spoolDay(t))
	s := newStore()
	fed(t, s, dir)
	want := []string{"session.start/", "turn.start/", "attention/permission", "tool.after/", "turn.end/"}
	if got := kinds(s.events); !reflect.DeepEqual(got, want) {
		t.Errorf("events:\n got %q\nwant %q", got, want)
	}
	for _, e := range s.events {
		if e.Session != "s1" || e.Project != "acme" || e.Agent != "builder-2" || e.At.IsZero() {
			t.Errorf("an event: %+v", e)
		}
	}
}

// A day is read on from the index's offset, a line with no newline yet
// read whole next time, and a day read to its end is not noted again.
func TestADayFedAsItGrowsNotesWhatOneFeedNotes(t *testing.T) {
	b := spoolDay(t)
	once := newStore()
	dir := t.TempDir()
	path := filepath.Join(dir, "2026-10-21.jsonl")
	write(t, path, b)
	fed(t, once, dir)
	for _, n := range []int{1, len(b) / 3, len(b)/2 + 7, len(b) - 1} {
		dir := t.TempDir()
		path := filepath.Join(dir, "2026-10-21.jsonl")
		s := newStore()
		write(t, path, b[:n])
		fed(t, s, dir)
		write(t, path, b)
		fed(t, s, dir)
		fed(t, s, dir)
		if !reflect.DeepEqual(s.events, once.events) || s.notes > 2 {
			t.Errorf("fed at %d, then whole, %d notes:\n got %q\nwant %q", n, s.notes, kinds(s.events), kinds(once.events))
		}
	}
}

// A day closed into .gz is the same source as the day it was, so what the
// plain file was read to is not read again, and a closed day read to its
// end is never opened again. While both are there, the plain one is the
// day.
func TestADayClosedIntoGzipIsReadOnNotAgain(t *testing.T) {
	b := spoolDay(t)
	dir := t.TempDir()
	plain := filepath.Join(dir, "2026-10-21.jsonl")
	write(t, plain, b[:len(b)/2])
	s := newStore()
	fed(t, s, dir)
	var z bytes.Buffer
	w := gzip.NewWriter(&z)
	if _, err := w.Write(b); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	write(t, plain+".gz", z.Bytes())
	if days, err := Days(dir); err != nil || len(days) != 1 || days[0] != plain {
		t.Errorf("both there, the days are %q, %v", days, err)
	}
	if err := os.Remove(plain); err != nil {
		t.Fatal(err)
	}
	fed(t, s, dir)
	notes := s.notes
	fed(t, s, dir)
	want := newStore()
	d2 := t.TempDir()
	write(t, filepath.Join(d2, "2026-10-21.jsonl"), b)
	fed(t, want, d2)
	if !reflect.DeepEqual(kinds(s.events), kinds(want.events)) || s.notes != notes {
		t.Errorf("closed after half was read, %d then %d notes:\n got %q\nwant %q", notes, s.notes, kinds(s.events), kinds(want.events))
	}
}

// AtEnd is true only while the store holds every day since to
// its end: a day never fed, or one grown since, is not; a day closed into
// gzip after it was read whole is, and a day before since is not asked.
//
// What it costs when this fails: status takes an agent's state from a
// hook event the index read, when a later one it has not read says
// another.
func TestAtEndIsEveryDayHeldToItsEnd(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	plain := filepath.Join(dir, "2026-10-21.jsonl")
	b := spoolDay(t)
	write(t, plain, b)
	write(t, filepath.Join(dir, "2026-10-01.jsonl"), b)
	s := newStore()
	at := func(want bool, when string) {
		t.Helper()
		if got, n, err := AtEnd(ctx, s, dir, day0.Add(-24*time.Hour)); err != nil || got != want || n != 1 {
			t.Errorf("%s: at its end %v, %d days, %v; want %v of one", when, got, n, err, want)
		}
	}
	at(false, "never fed")
	fed(t, s, dir)
	at(true, "fed")
	write(t, plain, append(b, line(t, TurnStart, "s1", 8, nil)...))
	at(false, "grown since")
	fed(t, s, dir)
	at(true, "fed again")
	var z bytes.Buffer
	w := gzip.NewWriter(&z)
	if _, err := w.Write(append(b, line(t, TurnStart, "s1", 8, nil)...)); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	write(t, plain+".gz", z.Bytes())
	if err := os.Remove(plain); err != nil {
		t.Fatal(err)
	}
	at(false, "closed, not yet read closed")
	fed(t, s, dir)
	at(true, "read closed")
	if got, n, err := AtEnd(ctx, s, filepath.Join(dir, "none"), day0); err != nil || !got || n != 0 {
		t.Errorf("no spool: %v %d %v", got, n, err)
	}
}

// A day before since is past the index's keep and is not read.
func TestADayPastTheKeepIsNotRead(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "2026-10-01.jsonl"), spoolDay(t))
	write(t, filepath.Join(dir, "notes.txt"), []byte("x\n"))
	s := newStore()
	fed(t, s, dir)
	if s.notes != 0 {
		t.Errorf("%d notes of a day past the keep", s.notes)
	}
	if err := Feed(context.Background(), s, filepath.Join(dir, "none"), day0); err != nil {
		t.Errorf("a spool not there: %v", err)
	}
}

// The spool's reader never panics on any day, and what it reads is an
// event of a session.
func FuzzSpoolFacts(f *testing.F) {
	f.Add([]byte(`{"v":1,"id":"a","ts":"2026-10-21T09:00:00Z","project":"acme","session":"s1","kind":"attention","src":"hook","data":{"why":3}}` + "\nx\n"))
	f.Add([]byte(`{"v":1,"id":"a","ts":"2026-10-21T09:00:00Z","project":"acme","session":"s1","machine":7,"kind":"attention","src":"hook"}` + "\n"))
	f.Fuzz(func(t *testing.T, b []byte) {
		dir := t.TempDir()
		write(t, filepath.Join(dir, "2026-10-21.jsonl"), b)
		s := newStore()
		if err := Feed(context.Background(), s, dir, day0.Add(-time.Hour)); err != nil {
			t.Fatal(err)
		}
		for _, e := range s.events {
			if e.Session == "" || e.Kind == "" || e.At.IsZero() {
				t.Errorf("%q: %+v", b, e)
			}
		}
	})
}
