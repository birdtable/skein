package capture

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/adapters/runtime/claude/transcript"
	transcriptfact "github.com/birdtable/skein/internal/kernel/fact"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/spec/factfake"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// asked is a record that counts what it is asked: where it holds a file,
// and that with the history of the file's rows, which costs a record eight
// more reads of its tables.
type asked struct {
	*factfake.FactRows
	where, history atomic.Int64
}

func (r *asked) FactsHeld(ctx context.Context, project string, id transcriptfact.FileID, read spec.FactRead) (transcriptfact.Held, bool, error) {
	if read.Steps < 0 && read.Messages < 0 {
		r.where.Add(1)
	} else {
		r.history.Add(1)
	}
	return r.FactRows.FactsHeld(ctx, project, id, read)
}

// worker is a Feed of tidy's record in rows as a worker just started has
// it, its clock moving past FullEvery between rounds where every is small.
func worker(t *testing.T, rows spec.FactRows, every time.Duration) *Feed {
	t.Helper()
	now := time.Date(2026, 12, 9, 7, 0, 0, 0, time.UTC)
	return New(t.Context(), Options{Project: "tidy", Rows: rows, Reader: transcript.Reader{}, Machine: "box", After: time.Hour, FullEvery: every,
		Bound: func() time.Duration { return time.Hour },
		Now:   func() time.Time { now = now.Add(time.Millisecond); return now }})
}

// round is one pass of f that leaves nothing unread.
func round(t *testing.T, f *Feed, agents []Agent) {
	t.Helper()
	if lines := f.Round(t.Context(), agents); len(lines) != 0 {
		t.Fatalf("a pass over readable folders says %q", lines)
	}
}

// A worker that restarts loses no fact and takes none twice, whatever
// became of a transcript while it was down: left as it was, grown, its last
// line finished, new, gone with another written at its path, or written
// over at the size it had or a smaller one. And one it found unchanged is read on when it grows later, in a full pass or in one
// between.
//
// What it costs when this fails: after an upgrade or a restart an agent's
// spend is short of what it spent, or counted again.
func TestARestartLosesNoFactAndTakesNoneTwice(t *testing.T) {
	t.Parallel()
	for name, every := range map[string]time.Duration{"every pass full": time.Nanosecond, "passes between": time.Hour} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			dir, rows := isolate.TempDir(t), &factfake.FactRows{}
			agents := []Agent{{Name: "builder", Folders: []string{dir}}}
			want := map[string]int64{} // path -> the tokens its replies spent, 5 out for each
			spend := func(id string, first int, in ...int) string {
				p := filepath.Join(dir, id+".jsonl")
				appendReplies(t, p, id, first, in...)
				for _, n := range in {
					want[p] += int64(n) + 5
				}
				return p
			}
			same, later := spend("same", 0, 100, 200), spend("later", 0, 400)
			spend("grown", 0, 300)
			torn, gone := spend("torn", 0, 500, 600), spend("gone", 0, 700)
			over, less := spend("over", 0, 900), spend("less", 0, 900, 950)
			whole, err := os.ReadFile(torn)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(torn, whole[:len(whole)-40], 0o600); err != nil { // its last line still being written
				t.Fatal(err)
			}
			round(t, worker(t, rows, every), agents)

			spend("grown", 1, 310, 320)
			if err := os.WriteFile(torn, whole, 0o600); err != nil {
				t.Fatal(err)
			}
			if err := os.Rename(gone, gone+".old"); err != nil { // kept, so its inode is not given again
				t.Fatal(err)
			}
			delete(want, gone)
			spend("gone", 0, 710) // another file, of the same size
			for p, in := range map[string]int{over: 910, less: 9} {
				delete(want, p)
				if err := os.Truncate(p, 0); err != nil { // the same file, written over
					t.Fatal(err)
				}
				spend(strings.TrimSuffix(filepath.Base(p), ".jsonl"), 0, in)
			}
			spend("new", 0, 800)
			check := func(when string) {
				t.Helper()
				for p, tokens := range want {
					st, err := os.Stat(p)
					if err != nil {
						t.Fatal(err)
					}
					if off, got, ok := held(t, rows, p); !ok || off != st.Size() || got != tokens {
						t.Errorf("%s: the record holds %d of %d bytes and %d tokens of %s (held %v), want all of them and %d",
							when, off, st.Size(), got, filepath.Base(p), ok, tokens)
					}
				}
			}
			f := worker(t, rows, every)
			round(t, f, agents)
			check("the first pass after a restart")
			round(t, f, agents)
			check("the pass after it")

			// grown after the worker found them as the record held them
			now := time.Now().Add(time.Hour) // hot, so a pass between full ones looks at them
			spend("later", 1, 410)
			spend("same", 2, 210)
			for _, p := range []string{later, same} {
				if err := os.Chtimes(p, now, now); err != nil {
					t.Fatal(err)
				}
			}
			round(t, f, agents)
			check("a transcript that grew since")
			round(t, worker(t, rows, every), agents)
			check("a second restart")
		})
	}
}

// A worker that restarts asks for a transcript's history only where the
// transcript has more than the record holds: of 2,000 transcripts of which 3
// grew, the history of 3, and where each other is held once, not again in
// the full passes after.
//
// What it costs when this fails: after every start of the Engine its
// database reads the whole history back, for as long as that takes every
// tool call's hook waits on it, and every full pass does it again for the
// transcripts past the cache's most.
func TestARestartAsksTheHistoryOnlyOfWhatGrew(t *testing.T) {
	t.Parallel()
	const files, grew = 2_000, 3
	dir, rows := isolate.TempDir(t), &asked{FactRows: &factfake.FactRows{}}
	agents := []Agent{{Name: "builder", Folders: []string{dir}}}
	for i := range files {
		session(t, dir, fmt.Sprintf("s%d", i), 100)
	}
	round(t, worker(t, rows, time.Nanosecond), agents)
	for i := range grew {
		id := fmt.Sprintf("s%d", i)
		appendReplies(t, filepath.Join(dir, id+".jsonl"), id, 1, 50)
	}
	rows.where.Store(0)
	rows.history.Store(0)
	f := worker(t, rows, time.Nanosecond)
	for range 3 {
		round(t, f, agents)
	}
	if w, h := rows.where.Load(), rows.history.Load(); h != grew || w != files {
		t.Errorf("3 passes after a restart asked the record for the history of %d transcripts and where it holds one %d times, want %d and %d", h, w, grew, files)
	}
	if p := f.Progress(); p.Taken != files || p.Of != files {
		t.Errorf("the pass counts %d of %d transcripts taken in, want all %d", p.Taken, p.Of, files)
	}
}

// A record that does not answer where it holds a file is asked once for
// it: the file is said unread and stays the next pass's to read, never
// counted taken in.
//
// What it costs when this fails: a pass beside an Engine that is down waits
// twice for each transcript, or a transcript is never read once it is back.
func TestARecordThatDoesNotSayWhereItHoldsAFileLeavesItToTheNextPass(t *testing.T) {
	t.Parallel()
	dir, rows := isolate.TempDir(t), &lastHeld{}
	agents := []Agent{{Name: "builder", Folders: []string{dir}}}
	session(t, dir, "s1", 100)
	round(t, worker(t, rows, time.Nanosecond), agents)
	f := worker(t, rows, time.Nanosecond)
	rows.down.Store(true)
	if lines := f.Round(t.Context(), agents); len(lines) != 1 || !strings.Contains(lines[0], "1 transcript(s) could not be read") {
		t.Errorf("a pass with the record down says %q, want its one transcript unread", lines)
	}
	if p := f.Progress(); p.Taken != 0 {
		t.Errorf("a pass with the record down counts %d transcripts taken in, want none", p.Taken)
	}
	rows.down.Store(false)
	round(t, f, agents)
	if p := f.Progress(); p.Taken != 1 {
		t.Errorf("the pass after counts %d transcripts taken in, want 1", p.Taken)
	}
}
