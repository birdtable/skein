package index

import (
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/birdtable/go-files/lock"

	"github.com/birdtable/skein/internal/kernel/fact"
)

// takeLock is another process's hold on dir's lock, on a descriptor of its
// own through go-files lock.Take, as the index takes it and the release of it, which the test's end makes too.
func takeLock(t *testing.T, dir string) (release func()) {
	t.Helper()
	other, err := lock.Take(filepath.Join(dir, Lock), "")
	if err != nil {
		t.Fatal(err)
	}
	var once sync.Once
	release = func() { once.Do(func() { _ = other.Release() }) }
	t.Cleanup(release)
	return release
}

// While another process holds the lock, a round writes nothing and
// says so at once, and the reader reads on.
func TestARoundWhileAnotherHoldsTheLockWritesNothing(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	x := open(t, dir)
	takeLock(t, dir)
	path := filepath.Join(t.TempDir(), "s.jsonl")
	id := file(t, path, []byte("{}\n"))
	fed := false
	if _, err := x.Round(ctx, Budget{}, func(Tx) error { fed = true; return nil }); !errors.Is(err, ErrLocked) || fed {
		t.Errorf("a round under another's lock: %v, fed %v", err, fed)
	}
	if h := x.Health(); h.Locked != 1 || h.Failed != 0 {
		t.Errorf("health %+v, want one round left to the lock's holder", h)
	}
	if _, ok := resume(t, x, id); ok {
		t.Error("a round under another's lock was kept")
	}
}

// A file reached through a link to its folder is the one file.
func TestAFileByALinksPathIsOneFile(t *testing.T) {
	t.Parallel()
	x := open(t, t.TempDir())
	folder := t.TempDir()
	path := filepath.Join(folder, "s.jsonl")
	id := file(t, path, []byte(`{"a":1}`+"\n"))
	advance(t, x, id, path, Position{}, 8, []byte("s"), fact.Facts{})
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(folder, link); err != nil {
		t.Fatal(err)
	}
	if _, ok := resume(t, x, identify(t, filepath.Join(link, "s.jsonl"))); !ok {
		t.Error("the file by a link's path is not the one kept")
	}
}

// An index that can't be opened is an error the caller reads past.
func TestAnIndexThatCannotBeOpenedSaysWhy(t *testing.T) {
	t.Parallel()
	notDir := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(notDir, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if x, err := Open(ctx, notDir, opts()); err == nil {
		x.Close()
		t.Error("an index in a file opened")
	}
}

// feeder is x's feeder with its notes held until the test flushes them,
// on a box of any load. It sets the feeder's own wait, never FlushAfter,
// which every other test's feeder starts from.
func feeder(t *testing.T, x *Index) *Feeder {
	t.Helper()
	fd := x.Feeder()
	fd.after = time.Hour
	return fd
}

// part is the facts of f whose line is in [from, to).
func part(f fact.Facts, from, to int64) fact.Facts {
	var out fact.Facts
	out.Sessions = f.Sessions
	for _, c := range f.Calls {
		if c.Offset >= from && c.Offset < to {
			out.Calls = append(out.Calls, c)
		}
	}
	for _, a := range f.Actions {
		if a.Offset >= from && a.Offset < to {
			out.Actions = append(out.Actions, a)
		}
	}
	for _, p := range f.Prompts {
		if p.Offset >= from && p.Offset < to {
			out.Prompts = append(out.Prompts, p)
		}
	}
	return out
}

// A cold start is one write transaction. Until
// its round a note is no state to resume from, as its facts are no rows
// yet, and a round the lock kept out keeps its notes for the next.
//
// What it costs when this fails: a view's first read is fifty write
// transactions, each an fsync, or the facts of a round another process
// locked out are lost until a rebuild.
func TestAColdStartIsOneRoundAndALockedRoundKeepsItsNotes(t *testing.T) {
	t.Parallel()
	dir, files := t.TempDir(), t.TempDir()
	x := open(t, dir)
	fd := feeder(t, x)
	var ids []FileID
	for i := range 50 {
		path := filepath.Join(files, fmt.Sprintf("%d.jsonl", i))
		id := file(t, path, []byte(strings.Repeat("x", 300)))
		if _, ok, err := fd.Resume(ctx, id); ok || err != nil {
			t.Fatal("a file never read is held")
		}
		fd.Note(id, path, 0, 300, []byte("s"), session(fmt.Sprintf("s%d", i), 2, t0))
		ids = append(ids, id)
	}
	if _, ok := resume(t, x, ids[0]); ok {
		t.Error("a note was written before its round")
	}
	if h, ok, err := fd.Resume(ctx, ids[0]); ok || err != nil {
		t.Errorf("a waiting note is resumed from, with no rows: %+v", h)
	}
	release := takeLock(t, dir)
	if _, err := fd.Flush(ctx, Budget{}); !errors.Is(err, ErrLocked) {
		t.Errorf("a flush under another's lock: %v", err)
	}
	release()
	w, err := fd.Flush(ctx, Budget{})
	if err != nil || len(w.Advanced) != 50 {
		t.Fatalf("the flush after: %v, %d advanced", err, len(w.Advanced))
	}
	if h := x.Health(); h.Commits != 1 || h.Locked != 1 {
		t.Errorf("health %+v, want one commit and one round left to the lock's holder", h)
	}
	if n := count(t, raw(t, dir), "SELECT count(*) FROM calls"); n != 100 {
		t.Errorf("%d calls, want 100", n)
	}
	if p, ok := resume(t, x, ids[0]); !ok || p.Offset != 300 {
		t.Errorf("after the round: %v %+v", ok, p)
	}
}

// Through the feeder, a file another process moved since this
// one read where the index held it is moved from where that process left
// it, read in the round, with every fact the feeder read, and none twice.
//
// What it costs when this fails: the view and a status reading one live
// transcript lose the facts of whichever wrote second.
func TestANoteIsMovedFromWhereAnotherProcessLeftIt(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	x, y := open(t, dir), open(t, dir)
	fd := feeder(t, x)
	path := filepath.Join(t.TempDir(), "s.jsonl")
	id := file(t, path, []byte(strings.Repeat("x", 700)))
	all := session("s1", 6, t0)
	if _, ok, err := fd.Resume(ctx, id); ok || err != nil {
		t.Fatal("held before any read")
	}
	advance(t, y, id, path, Position{}, 300, []byte("y"), part(all, 0, 300))
	fd.Note(id, path, 0, 700, []byte("x"), all)
	if w, err := fd.Flush(ctx, Budget{}); err != nil || len(w.Advanced) != 1 || w.Bytes != 400 {
		t.Fatalf("the flush: %v, %+v", err, w)
	}
	db := raw(t, dir)
	if n := count(t, db, "SELECT count(*) FROM calls"); n != 6 {
		t.Errorf("%d calls, want 6", n)
	}
	if n := count(t, db, `SELECT "offset" FROM sources`); n != 700 {
		t.Errorf("the offset is %d", n)
	}
}

// A file whose facts the index refuses fails alone, is counted, and
// stops no other file in its round.
//
// What it costs when this fails: one transcript Claude wrote oddly stops
// the index taking anything, for good.
func TestANoteTheIndexRefusesStopsNoOther(t *testing.T) {
	t.Parallel()
	dir, files := t.TempDir(), t.TempDir()
	x := open(t, dir)
	fd := feeder(t, x)
	bad, good := filepath.Join(files, "bad.jsonl"), filepath.Join(files, "good.jsonl")
	bid, gid := file(t, bad, []byte("{}\n")), file(t, good, []byte("{}\n"))
	orphan := fact.Facts{Actions: []fact.Action{{ID: "a", Call: "no-such-call", Session: "s", At: t0, Tool: "Read"}}}
	fd.Note(bid, bad, 0, 3, nil, orphan)
	fd.Note(gid, good, 0, 3, nil, session("s2", 1, t0))
	if _, err := fd.Flush(ctx, Budget{}); err != nil {
		t.Fatal(err)
	}
	if _, ok := resume(t, x, gid); ok {
		t.Error("a note with no state left one")
	}
	if n := count(t, raw(t, dir), `SELECT count(*) FROM sources WHERE "offset" = 3`); n != 1 {
		t.Errorf("%d sources advanced, want the good one", n)
	}
	if h := x.Health(); h.Failed != 1 || h.Commits != 1 {
		t.Errorf("health %+v", h)
	}
}

// After a note the index refused, the same file's next note
// starts past where the index holds it, and is refused too: the lines
// between were never written, so the file is not counted read there. Its
// feeder is told, and reads it again from where the index holds it.
//
// What it costs when this fails: a transcript's facts go missing for good
// behind an offset that says they were read.
func TestANoteAfterARefusedOneLeavesNoGap(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	x := open(t, dir)
	fd := feeder(t, x)
	path := filepath.Join(t.TempDir(), "s.jsonl")
	id := file(t, path, []byte(strings.Repeat("x", 600)))
	fd.Note(id, path, 0, 300, nil, fact.Facts{Actions: []fact.Action{{ID: "a", Call: "no-such-call", Session: "s", At: t0, Tool: "Read"}}})
	if _, err := fd.Flush(ctx, Budget{}); err != nil {
		t.Fatal(err)
	}
	fd.Note(id, path, 300, 600, nil, session("s1", 2, t0))
	if _, err := fd.Flush(ctx, Budget{}); err != nil {
		t.Fatal(err)
	}
	db := raw(t, dir)
	if n := count(t, db, `SELECT count(*) FROM sources WHERE "offset" > 0`); n != 0 {
		t.Errorf("%d sources moved past lines never written", n)
	}
	if n := count(t, db, "SELECT count(*) FROM calls"); n != 0 {
		t.Errorf("%d calls written after the gap", n)
	}
	if h := x.Health(); h.Failed != 1 || !fd.Refused(id) {
		t.Errorf("health %+v, want the refusal, told, and nothing more for the note behind it", h)
	}
}

// A round its timer started that the lock kept out
// keeps its notes and arms the timer again, so a quiet reader writes them
// once the lock is free, not only at Close.
//
// What it costs when this fails: a view that reads nothing new holds what
// it read until it is stopped, and loses it if it is killed.
func TestATimedRoundTheLockKeptOutTriesAgain(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	x := open(t, dir)
	fd := x.Feeder()
	fd.after = 20 * time.Millisecond
	path := filepath.Join(t.TempDir(), "s.jsonl")
	id := file(t, path, []byte(strings.Repeat("x", 300)))
	release := takeLock(t, dir)
	fd.Note(id, path, 0, 300, []byte("s"), session("s1", 1, t0))
	deadline := time.Now().Add(30 * time.Second)
	for x.Health().Locked == 0 {
		if time.Now().After(deadline) {
			t.Fatal("the timer never ran a round")
		}
		time.Sleep(5 * time.Millisecond)
	}
	release()
	for {
		if p, ok := resume(t, x, id); ok && p.Offset == 300 {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("the note was not written once the lock was free: %+v", x.Health())
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// A round writes no more than its budget's
// bytes, once past its first file. A note longer than what is left is
// written to the last line inside it with no state, and the rest waits for
// the next round, so a long transcript's cold parse is several rounds, and
// the file ends where one round would have left it.
//
// What it costs when this fails: a view's first tick over a busy
// machine's history is one write transaction of gigabytes, and every reader waits
// on it.
func TestARoundStopsAtItsBudgetAndLeavesTheRest(t *testing.T) {
	t.Parallel()
	dir, files := t.TempDir(), t.TempDir()
	x := open(t, dir)
	fd := feeder(t, x)
	var ids []FileID
	for i := range 4 {
		path := filepath.Join(files, fmt.Sprintf("%d.jsonl", i))
		id := file(t, path, []byte(strings.Repeat("x", 300)))
		fd.Note(id, path, 0, 300, []byte("s"), session(fmt.Sprintf("s%d", i), 2, t0))
		ids = append(ids, id)
	}
	w, err := fd.Flush(ctx, Budget{Bytes: 500})
	if err != nil || w.Bytes > 500 || w.Bytes < 300 {
		t.Fatalf("a round of 500 bytes: %v, %d bytes", err, w.Bytes)
	}
	rounds := 1
	for ; ; rounds++ {
		fd.mu.Lock()
		held := len(fd.notes)
		fd.mu.Unlock()
		if held == 0 {
			break
		}
		if w, err := fd.Flush(ctx, Budget{Bytes: 150}); err != nil || w.Bytes > 300 {
			t.Fatalf("round %d: %v, %d bytes", rounds+1, err, w.Bytes)
		}
		if rounds > 20 {
			t.Fatal("the notes never ran out")
		}
	}
	db := raw(t, dir)
	if n := count(t, db, `SELECT count(*) FROM sources WHERE "offset" = 300`); n != 4 {
		t.Errorf("%d files at their end after %d rounds, want 4", n, rounds)
	}
	if n := count(t, db, "SELECT count(*) FROM calls"); n != 8 {
		t.Errorf("%d calls, want 8", n)
	}
	for _, id := range ids {
		if p, ok := resume(t, x, id); !ok || string(p.State) != "s" {
			t.Errorf("a file written in parts kept no state at its end: %v %+v", ok, p)
		}
	}
}

// The view's sweep waits for a round with notes, so a reader with
// nothing new writes nothing, and spares a file read since its walk.
//
// What it costs when this fails: the view writes every two seconds, or
// retires a live transcript another process just read and parses it again.
func TestASweepWaitsForNotesAndSparesAFileReadSinceTheWalk(t *testing.T) {
	t.Parallel()
	dir, folder := t.TempDir(), t.TempDir()
	now := t0
	o := opts()
	o.Now = func() time.Time { return now }
	x, err := Open(ctx, dir, o)
	if err != nil {
		t.Fatal(err)
	}
	defer x.Close()
	fd := feeder(t, x)
	ids := map[string]FileID{}
	for _, n := range []string{"a", "b", "c"} {
		path := filepath.Join(folder, n+".jsonl")
		ids[n] = file(t, path, []byte("{}\n"))
		advance(t, x, ids[n], path, Position{}, 3, nil, fact.Facts{})
	}
	now = t0.Add(time.Minute)
	fd.Sweep([]FileID{ids["a"]}, []string{folder})
	if _, err := fd.Flush(ctx, Budget{}); err != nil || x.Health().Commits != 3 {
		t.Fatalf("a sweep alone: %v, %d commits", err, x.Health().Commits)
	}
	now = t0.Add(2 * time.Minute)
	// b is read by another round after the walk
	more := []byte("{}\n{}\n")
	ids["b"] = file(t, filepath.Join(folder, "b.jsonl"), more)
	advance(t, x, ids["b"], filepath.Join(folder, "b.jsonl"), Position{Offset: 3}, 6, nil, fact.Facts{})
	ids["a"] = file(t, filepath.Join(folder, "a.jsonl"), more)
	fd.Note(ids["a"], filepath.Join(folder, "a.jsonl"), 3, 6, nil, fact.Facts{})
	if _, err := fd.Flush(ctx, Budget{}); err != nil {
		t.Fatal(err)
	}
	db := raw(t, dir)
	for n, live := range map[string]int{"a": 1, "b": 1, "c": 0} {
		if got := count(t, db, "SELECT count(*) FROM sources WHERE path LIKE ? AND gone_at IS NULL", "%/"+n+".jsonl"); got != live {
			t.Errorf("%s: %d live, want %d", n, got, live)
		}
	}
}

// A message's later line is the one call again, its output as far as
// it grew, never less.
//
// What it costs when this fails: a call whose lines a round boundary cut
// keeps its first line's output, a fraction of what it spent.
func TestACallWrittenAgainKeepsItsLargestOutput(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	x := open(t, dir)
	path := filepath.Join(t.TempDir(), "s.jsonl")
	id := file(t, path, []byte(strings.Repeat("x", 300)))
	f := session("s1", 1, t0)
	advance(t, x, id, path, Position{}, 150, nil, f)
	f.Calls[0].Out, f.Calls[0].StopReason = 900, "end_turn"
	advance(t, x, id, path, Position{Offset: 150}, 250, nil, fact.Facts{Calls: f.Calls})
	f.Calls[0].Out = 5 // a line older than the last, read again from 0
	advance(t, x, id, path, Position{Offset: 250}, 300, nil, fact.Facts{Calls: f.Calls})
	db := raw(t, dir)
	if n := count(t, db, "SELECT tokens_out FROM calls"); n != 900 {
		t.Errorf("tokens_out %d, want 900", n)
	}
	if n := count(t, db, "SELECT count(*) FROM calls WHERE stop_reason = 'end_turn'"); n != 1 {
		t.Error("the stop reason was not kept")
	}
}

// A Flush that finds the queue empty because the timer took
// it returns only once the timer's round is done, so an owner that
// flushes and then reads, or closes, finds the notes written.
//
// The clock holds the timer's round at its start, the queue already taken,
// so the owner's Flush always comes while that round runs: two counted
// rounds, the timer's and the owner's own, and no sleep decides which
// takes the queue (100 rounds slept between were 9.3 s under
// race). The round is let go once the owner has flushed and read, or
// after a moment while the owner waits: the owner's Flush returns with
// the note written either way, and only a Flush that returned before the
// round was done reads it unwritten.
//
// What it costs when this fails: a status that flushes and exits loses
// what it read to a timer still writing, and the next start parses it
// all again.
func TestAFlushWaitsForTheRoundItsTimerStarted(t *testing.T) {
	t.Parallel()
	dir, files := t.TempDir(), t.TempDir()
	var hold atomic.Bool
	in, out := make(chan struct{}), make(chan struct{})
	o := opts()
	o.Now = func() time.Time {
		if hold.CompareAndSwap(true, false) { // the timer's round, at its start
			close(in)
			<-out
		}
		return t0
	}
	x, err := Open(ctx, dir, o)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(x.Close)
	fd := x.Feeder()
	note := func(i int) FileID {
		path := filepath.Join(files, fmt.Sprintf("%d.jsonl", i))
		id := file(t, path, []byte(strings.Repeat("x", 300)))
		fd.Note(id, path, 0, 300, []byte("s"), session(fmt.Sprintf("s%d", i), 1, t0))
		return id
	}

	// the timer takes the queue, and the owner flushes while its round runs
	fd.after = time.Microsecond
	hold.Store(true)
	id := note(0)
	<-in
	type read struct {
		p   Position
		ok  bool
		err error
	}
	got := make(chan read, 1)
	go func() {
		if _, err := fd.Flush(ctx, Budget{}); err != nil {
			got <- read{err: err}
			return
		}
		p, ok, err := x.Read().Resume(ctx, id)
		got <- read{p, ok, err}
	}()
	var r read
	select {
	case r = <-got: // returned while the timer's round was held
		close(out)
	case <-time.After(20 * time.Millisecond): // waiting on it, as it should
		close(out)
		r = <-got
	}
	if r.err != nil {
		t.Fatal(r.err)
	}
	if !r.ok || r.p.Offset != 300 {
		t.Errorf("the timer's note: not written when the owner's Flush returned: %v %+v", r.ok, r.p)
	}

	// no timer before the owner's: the owner's Flush writes it
	fd.after = time.Hour
	id = note(1)
	if _, err := fd.Flush(ctx, Budget{}); err != nil {
		t.Fatal(err)
	}
	if p, ok := resume(t, x, id); !ok || p.Offset != 300 {
		t.Errorf("the owner's note: not written when Flush returned: %v %+v", ok, p)
	}
}

// A file whose note the index refused is Refused once, so its
// feeder reads it again from where the index holds it, and the notes
// queued since are dropped. Refused again there, it is not told again and
// waits for the next process; written past it, it is a file like any.
//
// What it costs when this fails: one refused note keeps a transcript stale
// in the index for as long as the view runs, or a file the index always
// refuses is parsed again on every tick.
func TestARefusedFileIsToldOnceAndReadAgain(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	x := open(t, dir)
	fd := feeder(t, x)
	path := filepath.Join(t.TempDir(), "s.jsonl")
	id := file(t, path, []byte(strings.Repeat("x", 600)))
	orphan := fact.Facts{Actions: []fact.Action{{ID: "a", Call: "no-such-call", Session: "s", At: t0, Tool: "Read"}}}
	if fd.Refused(id) {
		t.Fatal("a file never noted is refused")
	}
	fd.Note(id, path, 0, 300, nil, orphan)
	if _, err := fd.Flush(ctx, Budget{}); err != nil {
		t.Fatal(err)
	}
	if !fd.Refused(id) || fd.Refused(id) {
		t.Fatal("a refused file is not told once")
	}
	// read again from 0, and refused there again
	fd.Note(id, path, 0, 300, nil, orphan)
	fd.Note(id, path, 300, 400, nil, session("s1", 1, t0))
	if _, err := fd.Flush(ctx, Budget{}); err != nil {
		t.Fatal(err)
	}
	if fd.Refused(id) {
		t.Error("a file refused again where it was is told again")
	}
	fd.Note(id, path, 400, 500, nil, session("s1", 1, t0))
	if _, err := fd.Flush(ctx, Budget{}); err != nil {
		t.Fatal(err)
	}
	if h := x.Health(); h.Failed != 2 {
		t.Errorf("health %+v, want the two refusals and nothing for the note behind them", h)
	}
	// read again, by the next process or once the fault is gone
	fd.Note(id, path, 0, 600, nil, session("s1", 2, t0))
	if _, err := fd.Flush(ctx, Budget{}); err != nil {
		t.Fatal(err)
	}
	if n := count(t, raw(t, dir), `SELECT "offset" FROM sources`); n != 600 {
		t.Errorf("the offset is %d, want 600", n)
	}
	id = file(t, path, []byte(strings.Repeat("x", 700)))
	fd.Note(id, path, 600, 700, nil, orphan)
	if _, err := fd.Flush(ctx, Budget{}); err != nil {
		t.Fatal(err)
	}
	if !fd.Refused(id) {
		t.Error("a file refused past where it was refused before is not told")
	}
}

// Work is a row per work fact, each until the next of its how, in
// whatever order the facts come and however often they come again. An
// older fact read after a newer one ends the row in force at its time and
// goes in ending where the next row begins; a ticket named again later is
// a row of its own.
//
// What it costs when this fails: a session's tickets overlap, so a call
// counts toward two, or a replay leaves the ticket it is on closed.
func TestWorkIsTheSameRowsInEveryOrder(t *testing.T) {
	t.Parallel()
	at := func(m int) time.Time { return t0.Add(time.Duration(m) * time.Minute) }
	// three facts are every case four were: an older fact read after a
	// newer one, one read between two (the middle one last), and a ticket
	// named again later; 6 orders, not 24 (5.5 s under race)
	facts := []fact.Work{
		{Session: "s1", How: fact.PRLink, Ticket: "acme/skein#1", At: at(1), Offset: 10},
		{Session: "s1", How: fact.PRLink, Ticket: "acme/skein#2", At: at(2), Offset: 20},
		{Session: "s1", How: fact.PRLink, Ticket: "acme/skein#1", At: at(3), Offset: 30},
	}
	want := fmt.Sprint([][3]any{
		{"acme/skein#1", ms(at(1)), ms(at(2))},
		{"acme/skein#2", ms(at(2)), ms(at(3))},
		{"acme/skein#1", ms(at(3)), nil},
	})
	var orders [][]int
	var permute func(p []int, k int)
	permute = func(p []int, k int) {
		if k == len(p) {
			orders = append(orders, slices.Clone(p))
		}
		for i := k; i < len(p); i++ {
			p[k], p[i] = p[i], p[k]
			permute(p, k+1)
			p[k], p[i] = p[i], p[k]
		}
	}
	permute([]int{0, 1, 2}, 0)
	if len(orders) != 6 {
		t.Fatalf("%d orders, want every one of 3 facts' 6", len(orders))
	}
	// one index, a session and a file per order: an index opened per order
	// was 9 s of this package's time under race. Each round carries every
	// order's next fact, each to its own session, so the 6 orders are four
	// rounds and not 24.
	dir := t.TempDir()
	x := open(t, dir)
	defer x.Close()
	db := raw(t, dir)
	type run struct {
		s    string
		id   FileID
		path string
	}
	runs := make([]run, len(orders))
	for k := range orders {
		s := fmt.Sprintf("s%d", k)
		path := filepath.Join(t.TempDir(), s+".jsonl")
		runs[k] = run{s, file(t, path, []byte(strings.Repeat("x", 100+k))), path}
	}
	of := func(s string, w fact.Work) fact.Work { w.Session = s; return w }
	for step := range len(facts) + 1 {
		pos := int64(10 * step)
		if _, err := x.Round(ctx, Budget{}, func(tx Tx) error {
			for k, r := range runs {
				f := session(r.s, 0, t0)
				if step < len(facts) {
					f.Work = []fact.Work{of(r.s, facts[orders[k][step]])}
				} else { // read again from 0, every fact at once
					for _, w := range facts {
						f.Work = append(f.Work, of(r.s, w))
					}
				}
				if err := tx.Advance(r.id, r.path, Position{Offset: pos}, pos+10, nil, f); err != nil {
					return err
				}
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	for k, r := range runs {
		if got := workRows(t, db, r.s); got != want {
			t.Errorf("in the order %v: %v, want %v", orders[k], got, want)
		}
	}
}

// workRows is session s's work rows in db, by time, as ticket, from and to.
func workRows(t *testing.T, db *sql.DB, s string) string {
	t.Helper()
	rows, err := db.QueryContext(ctx, "SELECT ticket, from_at, to_at FROM work WHERE session_id = ? ORDER BY from_at", s)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	var got [][3]any
	for rows.Next() {
		var c [3]any
		if err := rows.Scan(&c[0], &c[1], &c[2]); err != nil {
			t.Fatal(err)
		}
		got = append(got, c)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return fmt.Sprint(got)
}

// Close writes what its feeder holds a round of its budget at a
// time, so another process takes the lock between them, and stops only
// when nothing is held.
//
// What it costs when this fails: a view stopped after a cold start holds
// the lock for one round of its whole history, or leaves part of it for
// the next process to parse again.
func TestCloseWritesWhatIsHeldInBoundedRounds(t *testing.T) {
	t.Parallel()
	dir, files := t.TempDir(), t.TempDir()
	x, err := Open(ctx, dir, opts())
	if err != nil {
		t.Fatal(err)
	}
	fd := feeder(t, x)
	fd.budget = Budget{Bytes: 150}
	for i := range 4 {
		path := filepath.Join(files, fmt.Sprintf("%d.jsonl", i))
		fd.Note(file(t, path, []byte(strings.Repeat("x", 300))), path, 0, 300, []byte("s"), session(fmt.Sprintf("s%d", i), 2, t0))
	}
	x.Close()
	if h := x.Health(); h.Commits < 4 || h.Last != nil {
		t.Errorf("health %+v, want a round per file at least and no failure", h)
	}
	if n := count(t, raw(t, dir), `SELECT count(*) FROM sources WHERE "offset" = 300`); n != 4 {
		t.Errorf("%d files at their end after Close, want 4", n)
	}
}
