package factfeed

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"reflect"
	"sync/atomic"
	"testing"
	"time"

	transcriptfact "github.com/birdtable/skein/internal/kernel/fact"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/spec/factfake"
)

// read is how the suite's parser goes on from a file's rows.
func read() spec.FactRead { return spec.FactRead{Format: 2, Steps: 10, Messages: 10} }

// sessions are who the suite's sessions are: s1 builder-2's in acme, s2
// shop-lead's in tidy, s3 in no fleet; any other is not known yet.
func sessions() map[string][2]string {
	return map[string][2]string{"s1": {"acme", "builder-2"}, "s2": {"tidy", "shop-lead"}, "s3": {"", ""}}
}

// feeder is a Feeder of rows over acme and tidy, flushed only by hand,
// who its sessions are.
func feeder(t *testing.T, rows spec.FactRows, capBytes int64, who map[string][2]string) *Feeder {
	t.Helper()
	return New(t.Context(), Options{Rows: rows, Fleets: func() []string { return []string{"acme", "tidy"} }, Read: read(), Machine: "box",
		After: time.Hour, Cap: capBytes, Resolve: func(s string) (string, string, bool) {
			w, ok := who[s]
			return w[0], w[1], ok
		}})
}

// file is a transcript of session, on box, by its path.
func file(path string) transcriptfact.FileID {
	head := bytes.Repeat([]byte("{}\n"), 400)
	id := transcriptfact.Named("", path, int64(len(head)), head)
	id.Machine = "box"
	return id
}

// said is session's prompt and call at each of lines, its session named
// with the first.
func said(session string, lines ...int64) transcriptfact.Facts {
	at := time.Date(2026, 12, 7, 9, 0, 0, 0, time.UTC)
	var f transcriptfact.Facts
	for i, l := range lines {
		if i == 0 {
			f.Sessions = append(f.Sessions, transcriptfact.Session{ID: session, Kind: transcriptfact.Main, StartedAt: at})
		}
		id := session + "-" + string(rune('a'+i))
		f.Prompts = append(f.Prompts, transcriptfact.Prompt{ID: "p" + id, Session: session, Origin: "user", At: at, Offset: l})
		f.Calls = append(f.Calls, transcriptfact.Call{ID: "c" + id, Session: session, Prompt: "p" + id, Seq: int64(i + 1),
			At: at.Add(time.Minute), Model: "opus", In: 5, Out: 7, Offset: l + 10})
	}
	return f
}

// A file is put in its session's fleet: noted twice before a flush it is
// one put of both stretches, and it resumes at its end with the parser's
// state and the fold of every fact; its session is named its fleet's and
// agent's. A file of a session in no fleet is stored nowhere.
//
// What it costs when this fails: the view resumes a transcript from
// nothing, or from another fleet's rows, or every read adds a put.
func TestAFileIsPutInItsSessionsFleetAndResumesAtItsEnd(t *testing.T) {
	t.Parallel()
	rows := &factfake.FactRows{}
	f := feeder(t, rows, PutCap, sessions())
	a, none := file("/h/.claude/projects/a/s1.jsonl"), file("/h/.claude/projects/b/s3.jsonl")
	f.Note(a, "/h/.claude/projects/a/s1.jsonl", 0, 100, []byte("one"), said("s1", 0))
	f.Note(a, "/h/.claude/projects/a/s1.jsonl", 100, 200, []byte("two"), said("s1", 100))
	f.Note(none, "/h/.claude/projects/b/s3.jsonl", 0, 100, []byte("x"), said("s3", 0))
	if err := f.Flush(t.Context()); err != nil {
		t.Fatal(err)
	}
	if rows.Puts["acme"] != 1 || rows.Puts["tidy"] != 0 || rows.Puts[""] != 0 {
		t.Errorf("puts by fleet %v, want acme's one", rows.Puts)
	}
	held, ok, err := feeder(t, rows, PutCap, sessions()).Resume(t.Context(), a)
	if err != nil || !ok || held.Offset != 200 || string(held.State) != "two" {
		t.Fatalf("s1's file resumes at %d with %q (%v, %v), want 200 with two", held.Offset, held.State, ok, err)
	}
	all := said("s1", 0).And(said("s1", 100))
	all.Sessions[0].Project, all.Sessions[0].Agent = "acme", "builder-2"
	if want := transcriptfact.Fold(all, read().Steps, read().Messages); !reflect.DeepEqual(held.Past, want) {
		t.Errorf("s1's past is %+v, want %+v", held.Past, want)
	}
	if _, ok, err := f.Resume(t.Context(), none); err != nil || ok {
		t.Errorf("a file of no fleet resumes (%v, %v)", ok, err)
	}
}

// A file whose session is not known yet stores nothing and is refused once,
// so its feeder reads it again; once its session is known, a note from
// past its start is refused and told again, and one from its start is put.
//
// What it costs when this fails: a session's first stretch, read before
// its fleet named it, is never stored, or its feeder is told without end.
func TestAFileOfASessionNotKnownYetIsReadAgainOnceItIs(t *testing.T) {
	t.Parallel()
	rows := &factfake.FactRows{}
	who := sessions()
	f := feeder(t, rows, PutCap, who)
	id := file("/h/.claude/projects/a/s9.jsonl")
	f.Note(id, "/h/.claude/projects/a/s9.jsonl", 0, 100, []byte("one"), said("s9", 0))
	if err := f.Flush(t.Context()); err != nil {
		t.Fatal(err)
	}
	if !f.Refused(id) || f.Refused(id) {
		t.Fatal("a file of a session not known is not told once")
	}
	f.Note(id, "/h/.claude/projects/a/s9.jsonl", 100, 200, []byte("two"), said("s9", 100))
	if err := f.Flush(t.Context()); err != nil {
		t.Fatal(err)
	}
	if f.Refused(id) {
		t.Error("a session still not known is told again")
	}
	who["s9"] = [2]string{"acme", "hub"} // no flush runs now: its timer is an hour
	f.Note(id, "/h/.claude/projects/a/s9.jsonl", 200, 300, []byte("three"), said("s9", 200))
	if err := f.Flush(t.Context()); err != nil {
		t.Fatal(err)
	}
	if !f.Refused(id) {
		t.Fatal("a note from past where acme holds the file is not told")
	}
	f.Note(id, "/h/.claude/projects/a/s9.jsonl", 0, 300, []byte("three"), said("s9", 0, 100, 200))
	if err := f.Flush(t.Context()); err != nil {
		t.Fatal(err)
	}
	if held, ok, err := f.Resume(t.Context(), id); err != nil || !ok || held.Offset != 300 {
		t.Errorf("the file resumes at %d (%v, %v), want 300", held.Offset, ok, err)
	}
}

// A note heavier than a put carries is cut at its lines into puts that
// each fit, and its file is held at its end with its state; a sweep goes to
// every fleet, and a file it did not see is held no more.
//
// What it costs when this fails: a long transcript's put is refused by the
// socket's bound on every flush, or a swept file is resumed in a fleet the
// sweep never reached.
func TestAHeavyNoteIsCutIntoPutsAndASweepReachesEveryFleet(t *testing.T) {
	t.Parallel()
	rows := &factfake.FactRows{}
	f := feeder(t, rows, 1500, sessions())
	id := file("/h/.claude/projects/a/s1.jsonl")
	f.Note(id, "/h/.claude/projects/a/s1.jsonl", 0, 900, []byte("end"), said("s1", 0, 100, 200, 300, 400, 500, 600, 700, 800))
	if err := f.Flush(t.Context()); err != nil {
		t.Fatal(err)
	}
	if rows.Puts["acme"] < 2 {
		t.Errorf("a note over the cap went in %d puts", rows.Puts["acme"])
	}
	if held, ok, err := f.Resume(t.Context(), id); err != nil || !ok || held.Offset != 900 || string(held.State) != "end" {
		t.Fatalf("the cut file resumes at %d with %q (%v, %v), want 900 with end", held.Offset, held.State, ok, err)
	}
	tidy := file("/h/.claude/projects/b/s2.jsonl")
	f.Note(tidy, "/h/.claude/projects/b/s2.jsonl", 0, 100, []byte("t"), said("s2", 0))
	if err := f.Flush(t.Context()); err != nil {
		t.Fatal(err)
	}
	f.Sweep([]transcriptfact.FileID{tidy}, []string{"/h/.claude/projects"})
	f.Note(tidy, "/h/.claude/projects/b/s2.jsonl", 100, 200, []byte("t2"), said("s2", 100))
	if err := f.Flush(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := feeder(t, rows, PutCap, sessions()).Resume(t.Context(), id); err != nil || ok {
		t.Errorf("a file the sweep did not see, in acme, still resumes (%v, %v)", ok, err)
	}
	if _, ok, err := feeder(t, rows, PutCap, sessions()).Resume(t.Context(), tidy); err != nil || !ok {
		t.Errorf("a file the sweep saw no longer resumes (%v, %v)", ok, err)
	}
}

// A sweep with no note to go with it is put to every fleet, by a flush or
// by Close, and a file it did not see is held there no more.
//
// What it costs when this fails: a walk that found nothing new never tells
// the record a file is gone, and the view resumes a file deleted hours ago.
func TestASweepAloneReachesEveryFleet(t *testing.T) {
	t.Parallel()
	rows := &factfake.FactRows{}
	f := feeder(t, rows, PutCap, sessions())
	acme, tidy := file("/h/.claude/projects/a/s1.jsonl"), file("/h/.claude/projects/b/s2.jsonl")
	f.Note(acme, "/h/.claude/projects/a/s1.jsonl", 0, 100, []byte("a"), said("s1", 0))
	f.Note(tidy, "/h/.claude/projects/b/s2.jsonl", 0, 100, []byte("t"), said("s2", 0))
	if err := f.Flush(t.Context()); err != nil {
		t.Fatal(err)
	}
	f.Sweep(nil, []string{"/h/.claude/projects"})
	if err := f.Close(t.Context()); err != nil {
		t.Fatal(err)
	}
	for _, id := range []transcriptfact.FileID{acme, tidy} {
		if _, ok, err := feeder(t, rows, PutCap, sessions()).Resume(t.Context(), id); err != nil || ok {
			t.Errorf("a file the sweep did not see still resumes (%v, %v)", ok, err)
		}
	}
}

// notOwned is rows of an engine that keeps acme, not tidy, and bare in a
// database that keeps no facts.
type notOwned struct{ *factfake.FactRows }

func (r notOwned) FactsHeld(ctx context.Context, project string, id transcriptfact.FileID, read spec.FactRead) (transcriptfact.Held, bool, error) {
	switch project {
	case "tidy":
		return transcriptfact.Held{}, false, spec.ErrEngineNotOwned
	case "bare":
		return transcriptfact.Held{}, false, spec.ErrNoFacts
	}
	return r.FactRows.FactsHeld(ctx, project, id, read)
}

func (r notOwned) PutFacts(ctx context.Context, project string, notes []spec.FactNote, sweeps []spec.FactSweep) (spec.FactRound, error) {
	switch project {
	case "tidy":
		return spec.FactRound{}, spec.ErrEngineNotOwned
	case "bare":
		return spec.FactRound{}, spec.ErrNoFacts
	}
	return r.FactRows.PutFacts(ctx, project, notes, sweeps)
}

// A parser names a file with no machine: the feeder puts it as read on its
// own, and it resumes by the parser's name of it. A fleet the engine does
// not keep is passed over, by a resume and by a flush, which stores its
// files nowhere and fails nothing.
//
// What it costs when this fails: every transcript is refused for naming
// no machine and read from its start, or one fleet the engine has not
// taken stops every other's.
func TestAFileIsReadOnTheFeedersMachineAndAnUnkeptFleetIsPassedOver(t *testing.T) {
	t.Parallel()
	rows := notOwned{&factfake.FactRows{}}
	f := feeder(t, rows, PutCap, sessions())
	head := bytes.Repeat([]byte("{}\n"), 400)
	acme := transcriptfact.Named("", "/h/.claude/projects/a/s1.jsonl", int64(len(head)), head)
	tidy := transcriptfact.Named("", "/h/.claude/projects/b/s2.jsonl", int64(len(head)), head)
	f.Note(acme, "/h/.claude/projects/a/s1.jsonl", 0, 100, []byte("a"), said("s1", 0))
	f.Note(tidy, "/h/.claude/projects/b/s2.jsonl", 0, 100, []byte("t"), said("s2", 0))
	if err := f.Flush(t.Context()); err != nil {
		t.Fatalf("a flush with a fleet the engine does not keep: %v", err)
	}
	if held, ok, err := feeder(t, rows, PutCap, sessions()).Resume(t.Context(), acme); err != nil || !ok || held.Offset != 100 {
		t.Errorf("a file named with no machine resumes at %d (%v, %v), want 100", held.Offset, ok, err)
	}
	if _, ok, err := feeder(t, rows, PutCap, sessions()).Resume(t.Context(), tidy); err != nil || ok {
		t.Errorf("a file of a fleet the engine does not keep resumes (%v, %v)", ok, err)
	}
}

// downRows is an engine that does not answer.
type downRows struct{}

func (downRows) FactsHeld(context.Context, string, transcriptfact.FileID, spec.FactRead) (transcriptfact.Held, bool, error) {
	return transcriptfact.Held{}, false, spec.ErrEngineDown
}

func (downRows) PutFacts(context.Context, string, []spec.FactNote, []spec.FactSweep) (spec.FactRound, error) {
	return spec.FactRound{}, spec.ErrEngineDown
}

// A fleet whose database keeps no facts holds no file and takes none: a
// resume passes it over to the next fleet, and a flush stores its files
// nowhere. An engine that is down is an error, not nothing held: a worker
// with no Engine has nowhere to put what it reads, so a read from the start
// is cost with no result, and the file is tried again at the next round.
//
// What it costs when this fails: a machine whose engine is down, or one
// fleet on a database of an older make, shows no transcript at all.
func TestAFleetWithNoFactsAndADownEngineHoldNothing(t *testing.T) {
	t.Parallel()
	head := bytes.Repeat([]byte("{}\n"), 400)
	rows := notOwned{&factfake.FactRows{}}
	who := map[string][2]string{"s1": {"acme", "builder-2"}, "s4": {"bare", "hub"}}
	mk := func(r spec.FactRows) *Feeder {
		return New(t.Context(), Options{Rows: r, Fleets: func() []string { return []string{"bare", "acme"} }, Read: read(), Machine: "box",
			After: time.Hour, Resolve: func(s string) (string, string, bool) { w, ok := who[s]; return w[0], w[1], ok }})
	}
	acme := transcriptfact.Named("", "/h/.claude/projects/a/s1.jsonl", int64(len(head)), head)
	bare := transcriptfact.Named("", "/h/.claude/projects/b/s4.jsonl", int64(len(head)), head)
	f := mk(rows)
	f.Note(acme, "/h/.claude/projects/a/s1.jsonl", 0, 100, []byte("a"), said("s1", 0))
	f.Note(bare, "/h/.claude/projects/b/s4.jsonl", 0, 100, []byte("b"), said("s4", 0))
	if err := f.Flush(t.Context()); err != nil {
		t.Fatalf("a flush with a fleet that keeps no facts: %v", err)
	}
	if held, ok, err := mk(rows).Resume(t.Context(), acme); err != nil || !ok || held.Offset != 100 {
		t.Errorf("a file past a fleet that keeps no facts resumes at %d (%v, %v), want 100", held.Offset, ok, err)
	}
	if _, ok, err := mk(downRows{}).Resume(t.Context(), acme); !errors.Is(err, spec.ErrEngineDown) || ok {
		t.Errorf("a resume with the engine down: held %v, %v; want nothing held and the engine's error", ok, err)
	}
}

// slowRows is a record that takes each put in, counted, and answers none
// before its caller gives up.
type slowRows struct {
	*factfake.FactRows
	puts atomic.Int32
}

func (r *slowRows) PutFacts(ctx context.Context, project string, notes []spec.FactNote, sweeps []spec.FactSweep) (spec.FactRound, error) {
	r.puts.Add(1)
	<-ctx.Done()
	return spec.FactRound{}, fmt.Errorf("the record gave no answer: %w", ctx.Err())
}

// A put that gets no answer in time is not sent again while the record may
// still be writing it: its file's notes wait, with what is read after, for
// PutHold, and then go in one put.
//
// What it costs when this fails: a busy Engine is sent the same history
// each round, puts it again behind the first, and its queue only grows.
func TestAPutWithNoAnswerIsNotSentAgainWhileItMayStillBeWritten(t *testing.T) {
	t.Parallel()
	rows := &slowRows{FactRows: &factfake.FactRows{}}
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	f := New(t.Context(), Options{Rows: rows, Fleets: func() []string { return []string{"acme"} }, Read: read(), Machine: "box",
		After: time.Hour, Now: func() time.Time { return now }, Resolve: func(s string) (string, string, bool) {
			w, ok := sessions()[s]
			return w[0], w[1], ok
		}})
	a := file("/h/.claude/projects/a/s1.jsonl")
	flush := func() error {
		ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
		defer cancel()
		return f.Flush(ctx)
	}
	f.Note(a, "/h/.claude/projects/a/s1.jsonl", 0, 100, []byte("one"), said("s1", 0))
	if err := flush(); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("a put with no answer flushed with %v", err)
	}
	f.Note(a, "/h/.claude/projects/a/s1.jsonl", 100, 200, []byte("two"), said("s1", 100))
	now = now.Add(PutHold / 2)
	if err := flush(); err != nil || rows.puts.Load() != 1 {
		t.Errorf("a flush within PutHold of a put with no answer: %v, and %d puts, want the notes held and 1 put", err, rows.puts.Load())
	}
	now = now.Add(PutHold)
	_ = flush()
	if rows.puts.Load() != 2 {
		t.Errorf("past PutHold the held notes went in %d puts in all, want 2", rows.puts.Load())
	}
}
