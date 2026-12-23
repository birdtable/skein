package inbox

import (
	"context"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// fakeRows is spec.InboxRows of the test's own, as the store keeps it: a
// note's seq the next of the fleet's, a repeat of an id changing nothing.
type fakeRows struct {
	mu    sync.Mutex
	seq   int64
	notes []spec.HeldNote
	// let is each note let go: when, and why where it was dropped.
	let map[string]string
}

func (f *fakeRows) HoldNote(_ context.Context, n spec.HeldNote) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if n.ID == "" {
		return spec.ErrRefusedRow
	}
	if slices.ContainsFunc(f.notes, func(h spec.HeldNote) bool { return h.ID == n.ID && h.Agent == n.Agent }) {
		return nil
	}
	f.seq++
	n.Seq = f.seq
	f.notes = append(f.notes, n)
	return nil
}

func (f *fakeRows) HeldNotes(_ context.Context, project, machine, agent string) ([]spec.HeldNote, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []spec.HeldNote
	for _, n := range f.notes {
		if n.Project == project && n.Machine == machine && n.Agent == agent {
			out = append(out, n)
		}
	}
	return out, nil
}

func (f *fakeRows) HandNotes(_ context.Context, _, _, agent string, ids []string, at time.Time) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i := range f.notes {
		if f.notes[i].Agent == agent && slices.Contains(ids, f.notes[i].ID) && f.notes[i].Handed.IsZero() {
			f.notes[i].Handed = at
		}
	}
	return nil
}

func (f *fakeRows) DropNotes(_ context.Context, _, _, agent string, l spec.LetGo) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.let == nil {
		f.let = map[string]string{}
	}
	for _, id := range l.IDs {
		f.let[id] = l.At.Format(time.Kitchen) + " " + l.Why
	}
	f.notes = slices.DeleteFunc(f.notes, func(n spec.HeldNote) bool { return n.Agent == agent && slices.Contains(l.IDs, n.ID) })
	return nil
}

func rowsOver(in spec.InboxRows) Rows {
	return Rows{Open: func(string, string) (spec.InboxRows, error) { return in, nil }, Machine: func() string { return "box" },
		Now: func() time.Time { return time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC) }}
}

// Every Store keeps an agent's notes alike: held in order until taken, a
// hand marking what it read redelivered, a later note never taken by an
// earlier mark, a read past a mark leaving out what it covers, a drop
// withdrawing one note, and each note held, nudge and kick moving the file
// the agent's hook watches, and a move to another name taking every note
// held, in order. Rows is the fleet's table through the Engine, Memory
// the fake.
//
// What it costs when this fails: moving the inbox onto the Engine's table
// changes what a session is told: a note twice, a note lost, or one
// delivered behind a later one.
func TestEveryStoreKeepsAnAgentsNotesAlike(t *testing.T) {
	t.Parallel()
	for name, s := range map[string]Store{"rows": rowsOver(&fakeRows{}), "memory": NewMemory()} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			d, at := paths.Dirs{State: isolate.TempDir(t)}, time.Date(2026, 12, 7, 9, 0, 0, 0, time.UTC)
			watched, err := s.Watched(d, "acme", "builder-2")
			if err != nil {
				t.Fatal(err)
			}
			moved := func(what string, before string) string {
				t.Helper()
				now := Stamp(watched)
				if now == before {
					t.Errorf("%s: the watched file did not move", what)
				}
				return now
			}
			stamp := Stamp(watched)
			ids := func(notes []Note) (out []string) {
				for _, n := range notes {
					out = append(out, n.ID)
					if n.Redelivered {
						out[len(out)-1] += "*"
					}
				}
				return out
			}
			held := func(what string, past int, want ...string) int {
				t.Helper()
				got, mark, err := s.Held(d, "acme", "builder-2", past)
				if err != nil || !slices.Equal(ids(got), want) {
					t.Errorf("%s: held %v (%v), want %v", what, ids(got), err, want)
				}
				return mark
			}
			for _, n := range []Note{{ID: "send-1", At: at, From: "hub", Text: "take #7"}, {ID: "watch-2", At: at, From: "skein", Text: "ci", Quiet: true}} {
				if err := s.Post(t.Context(), d, "acme", "builder-2", n); err != nil {
					t.Fatal(err)
				}
				stamp = moved("a note held", stamp)
			}
			first := held("two held", 0, "send-1", "watch-2")
			if err := s.Handed(d, "acme", "builder-2", first); err != nil {
				t.Fatal(err)
			}
			held("handed", 0, "send-1*", "watch-2*")
			if err := s.Post(t.Context(), d, "acme", "builder-2", Note{ID: "send-3", At: at, From: "hub", Text: "and #8"}); err != nil {
				t.Fatal(err)
			}
			last := held("a later note", 0, "send-1*", "watch-2*", "send-3")
			if err := s.TakeTo(t.Context(), d, "acme", "builder-2", first); err != nil {
				t.Fatal(err)
			}
			held("taken to the first mark", 0, "send-3")
			held("past the last mark", last)
			if err := s.Drop(t.Context(), d, "acme", "builder-2", spec.LetGo{IDs: []string{"send-3"}, At: at, Why: "withdrawn"}); err != nil {
				t.Fatal(err)
			}
			held("dropped", 0)
			stamp = Stamp(watched)
			if err := s.Nudge(t.Context(), d, "acme", "builder-2"); err != nil {
				t.Fatal(err)
			}
			stamp = moved("a nudge", stamp)
			if err := s.Kick(t.Context(), d, "acme", "builder-2", at); err != nil {
				t.Fatal(err)
			}
			moved("a kick", stamp)
			if got, _, err := s.Held(d, "acme", "hub", 0); err != nil || len(got) != 0 {
				t.Errorf("hub's notes: %v, %v", ids(got), err)
			}
			for _, id := range []string{"send-4", "send-5"} {
				if err := s.Post(t.Context(), d, "acme", "builder-2", Note{ID: id, At: at, From: "hub", Text: id}); err != nil {
					t.Fatal(err)
				}
			}
			if err := s.Handed(d, "acme", "builder-2", held("before the move", 0, "send-4", "send-5")); err != nil {
				t.Fatal(err)
			}
			if n, err := moveIn(t.Context(), s, d, "acme", "builder-2", "fixer-1"); n != 2 || err != nil {
				t.Errorf("the move: %d, %v; want 2 moved", n, err)
			}
			held("after the move", 0)
			if got, _, err := s.Held(d, "acme", "fixer-1", 0); err != nil || !slices.Equal(ids(got), []string{"send-4", "send-5"}) {
				t.Errorf("fixer-1's notes after the move: %v, %v; want send-4 and send-5, not handed", ids(got), err)
			}
		})
	}
}

// The table's Store says what the Engine said: a note it could not hold is
// its error, and writes no wake for it; and an old inbox file in the
// agent's folder is neither read nor written.
//
// What it costs when this fails: a note the Engine never kept is answered
// as sent, or a note from before the move is delivered again, or lost
// into a file no one reads.
func TestTheTablesStoreSaysWhatTheEngineSaid(t *testing.T) {
	t.Parallel()
	d, at := paths.Dirs{State: isolate.TempDir(t)}, time.Date(2026, 12, 7, 9, 0, 0, 0, time.UTC)
	down := Rows{Open: func(string, string) (spec.InboxRows, error) { return nil, spec.ErrEngineDown }, Machine: func() string { return "box" }}
	if err := down.Post(t.Context(), d, "acme", "builder-2", Note{ID: "send-1", At: at, From: "hub", Text: "x"}); !errors.Is(err, spec.ErrEngineDown) {
		t.Errorf("a note with the Engine down: %v, want ErrEngineDown", err)
	}
	if _, _, err := down.Held(d, "acme", "builder-2", 0); !errors.Is(err, spec.ErrEngineDown) {
		t.Errorf("a read with the Engine down: %v, want ErrEngineDown", err)
	}
	if w, _ := down.Watched(d, "acme", "builder-2"); Stamp(w) != w+" none;" {
		t.Errorf("a note the Engine did not keep wrote the wake: %s", Stamp(w))
	}

	wake, err := down.Watched(d, "acme", "builder-2")
	if err != nil {
		t.Fatal(err)
	}
	old := filepath.Join(filepath.Dir(wake), "inbox.jsonl")
	if err := os.MkdirAll(filepath.Dir(old), 0o700); err != nil {
		t.Fatal(err)
	}
	line := []byte(`{"id":"send-0","at":"2026-12-06T09:00:00Z","from":"hub","text":"from before"}` + "\n")
	if err := os.WriteFile(old, line, 0o600); err != nil {
		t.Fatal(err)
	}
	s := rowsOver(&fakeRows{})
	if err := s.Post(t.Context(), d, "acme", "builder-2", Note{ID: "send-1", At: at, From: "hub", Text: "now"}); err != nil {
		t.Fatal(err)
	}
	got, _, err := s.Held(d, "acme", "builder-2", 0)
	if err != nil || len(got) != 1 || got[0].ID != "send-1" {
		t.Errorf("with an old inbox file beside it, held %+v, %v; want send-1 alone", got, err)
	}
	if b, err := os.ReadFile(old); err != nil || string(b) != string(line) {
		t.Errorf("the old inbox file was written: %q, %v", b, err)
	}
}

// A program that wired no Store has every note refused, naming the seam,
// and nothing written; only the watched file is still known, as it is the
// same for every Store.
//
// What it costs when this fails: a note is answered as held, in a store
// no session reads, and is lost.
func TestNoStoreWiredRefusesANote(t *testing.T) {
	t.Parallel()
	d, at := paths.Dirs{State: isolate.TempDir(t)}, time.Date(2026, 12, 8, 9, 0, 0, 0, time.UTC)
	var s Store = unwired{}
	if err := postTo(t.Context(), s, d, "acme", "builder-2", Note{ID: "send-1", At: at, From: "hub", Text: "x"}); !errors.Is(err, errUnwired) || !strings.Contains(err.Error(), "inbox.Use") {
		t.Errorf("a note with no Store wired: %v, want it refused naming inbox.Use", err)
	}
	if _, _, err := s.Held(d, "acme", "builder-2", 0); !errors.Is(err, errUnwired) {
		t.Errorf("a read with no Store wired: %v", err)
	}
	if err := s.Nudge(t.Context(), d, "acme", "builder-2"); !errors.Is(err, errUnwired) {
		t.Errorf("a nudge with no Store wired: %v", err)
	}
	w, err := s.Watched(d, "acme", "builder-2")
	if err != nil || filepath.Base(w) != "wake" {
		t.Fatalf("the watched file with no Store wired: %q, %v", w, err)
	}
	if entries, _ := os.ReadDir(d.State); len(entries) != 0 {
		t.Errorf("an unwired inbox wrote under the state folder: %v", entries)
	}
}

// The tables' store tells the table when each note left the inbox and,
// for a drop, why: a take at the store's clock, a drop at its own time or,
// with none, the clock's, with the reason its caller gave.
//
// What it costs when this fails: the inbox keeps a taken or dropped note's
// row with no mark of when it went, or a drop's reason only in the ledger.
func TestTheTablesStoreMarksWhatLeftTheInbox(t *testing.T) {
	t.Parallel()
	d, at := paths.Dirs{State: isolate.TempDir(t)}, time.Date(2026, 12, 7, 9, 0, 0, 0, time.UTC)
	f := &fakeRows{}
	s := rowsOver(f)
	for _, id := range []string{"send-1", "send-2", "send-3"} {
		if err := s.Post(t.Context(), d, "acme", "builder-2", Note{ID: id, At: at, From: "hub", Text: id}); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.Drop(t.Context(), d, "acme", "builder-2", spec.LetGo{IDs: []string{"send-1"}, At: at.Add(30 * time.Minute), Why: "withdrawn by hub"}); err != nil {
		t.Fatal(err)
	}
	if err := s.Drop(t.Context(), d, "acme", "builder-2", spec.LetGo{IDs: []string{"send-3"}, At: time.Time{}, Why: "its ticket moved on"}); err != nil {
		t.Fatal(err)
	}
	_, mark, err := s.Held(d, "acme", "builder-2", 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.TakeTo(t.Context(), d, "acme", "builder-2", mark); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"send-1": "9:30AM withdrawn by hub", "send-2": "10:00AM ", "send-3": "10:00AM its ticket moved on"}
	if !maps.Equal(f.let, want) {
		t.Errorf("the notes let go: %v, want %v", f.let, want)
	}
}

// given is an inbox table that notes the deadline each note's hold was
// given.
type given struct {
	fakeRows
	by []time.Time
}

func (g *given) HoldNote(ctx context.Context, n spec.HeldNote) error {
	if dl, ok := ctx.Deadline(); ok {
		g.mu.Lock()
		g.by = append(g.by, dl)
		g.mu.Unlock()
	}
	return g.fakeRows.HoldNote(ctx, n)
}

// A command's note is a write through the Engine, which may make the
// fleet's database first, so its hold waits as long as an Engine write
// may; a hook's waits rowsWait, inside its budget (R9).
//
// What it costs when this fails: skein agent send on a loaded machine says it
// could not post to the inbox while the Engine is up and committing, or a
// hook outlives its budget waiting on one.
func TestACommandsNoteWaitsAsLongAsAnEngineWriteAndAHooksDoesNot(t *testing.T) {
	t.Parallel()
	d := paths.Dirs{State: isolate.TempDir(t)}
	for _, c := range []struct {
		hook bool
		want time.Duration
	}{{false, spec.EngineWriteWait}, {true, rowsWait}} {
		in := &given{}
		r := rowsOver(in)
		r.Hook = c.hook
		before := time.Now()
		if err := r.Post(t.Context(), d, "acme", "builder-2", Note{ID: "send-1", At: before, From: "hub", Text: "x"}); err != nil {
			t.Fatal(err)
		}
		after := time.Now()
		if len(in.by) != 1 || in.by[0].Before(before.Add(c.want)) || in.by[0].After(after.Add(c.want)) {
			t.Errorf("hook %v: the hold's deadline was %v, want %v after the post began, by %v", c.hook, in.by, c.want, before.Add(c.want))
		}
	}
}

// waitRows is fakeRows that hold a read until a note comes: what each read
// and nudge asked.
type waitRows struct {
	fakeRows
	after  []int64
	nudged []string
	err    error
}

func (w *waitRows) NoteWithin(ctx context.Context, project, machine, agent string, after int64, _ time.Duration) ([]spec.HeldNote, error) {
	w.after = append(w.after, after)
	got, err := w.HeldNotes(ctx, project, machine, agent)
	return slices.DeleteFunc(got, func(n spec.HeldNote) bool { return n.Seq <= after }), err
}

func (w *waitRows) NudgeNotes(_ context.Context, project, machine, agent string, _ time.Time) error {
	w.nudged = append(w.nudged, project+"/"+machine+"/"+agent)
	return w.err
}

// The table's Store holds a read for a note and gives back the mark to wait
// past next, the last note's, or the one it was given where none came, also
// through a reader that keeps its reads (readOnce); a nudge and a kick
// answer that read, and are done once the wake file is written though the
// Engine did not hear them. Rows that hold no such read say so.
//
// What it costs when this fails: an idle session is told of one note over
// and over, or a stand-down's nudge waits for the files' next look.
func TestTheTablesStoreHoldsAReadForANote(t *testing.T) {
	t.Parallel()
	d, at := paths.Dirs{State: isolate.TempDir(t)}, time.Date(2026, 12, 7, 9, 0, 0, 0, time.UTC)
	w := &waitRows{err: spec.ErrEngineDown}
	s := rowsOver(w)
	for _, id := range []string{"send-1", "send-2"} {
		if err := s.Post(t.Context(), d, "acme", "builder-2", Note{ID: id, At: at, From: "hub", Text: id}); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []struct{ after, want int }{{0, 2}, {2, 2}} {
		if mark, err := noteWaiterOf(readOnce{Store: s}).NoteWithin(t.Context(), d, "acme", "builder-2", c.after, time.Minute); err != nil || mark != c.want {
			t.Errorf("a read held past %d: mark %d, %v, want %d", c.after, mark, err, c.want)
		}
	}
	file, err := s.Watched(d, "acme", "builder-2")
	if err != nil {
		t.Fatal(err)
	}
	for name, nudge := range map[string]func() error{
		"a nudge": func() error { return s.Nudge(t.Context(), d, "acme", "builder-2") },
		"a kick":  func() error { return s.Kick(t.Context(), d, "acme", "builder-2", at) },
	} {
		before, n := Stamp(file), len(w.nudged)
		if err := nudge(); err != nil || Stamp(file) == before {
			t.Errorf("%s the Engine did not hear: %v, want the wake file written and no error", name, err)
		}
		if got := w.nudged[n:]; !slices.Equal(got, []string{"acme/box/builder-2"}) {
			t.Errorf("%s told the Engine %q, want its agent once", name, got)
		}
	}
	if _, err := noteWaiterOf(rowsOver(&fakeRows{})).NoteWithin(t.Context(), d, "acme", "builder-2", 0, time.Minute); !errors.Is(err, spec.ErrNoNoteWait) {
		t.Errorf("rows that hold no read: %v, want ErrNoNoteWait", err)
	}
}
