package capture

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/adapters/runtime/claude/transcript"
	"github.com/birdtable/skein/internal/kernel/spec/factfake"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// keeping is a Feed of tidy's record in rows, every pass full, that keeps
// at most keep bytes of the transcripts.
func keeping(t *testing.T, rows *asked, keep int64) *Feed {
	t.Helper()
	return New(t.Context(), Options{Project: "tidy", Rows: rows, Reader: transcript.Reader{}, Machine: "box", After: time.Hour, FullEvery: time.Nanosecond,
		Keep: keep, Bound: func() time.Duration { return time.Hour }, Now: time.Now})
}

// grows appends one reply to p and is how many bytes that was.
func grows(t *testing.T, p, id string, n int) int64 {
	t.Helper()
	was := sizeOf(t, p)
	appendReplies(t, p, id, n, 50)
	return sizeOf(t, p) - was
}

func sizeOf(t *testing.T, p string) int64 {
	t.Helper()
	st, err := os.Stat(p)
	if err != nil {
		t.Fatal(err)
	}
	return st.Size()
}

// A quiet transcript is let go of once the record holds it, no later pass
// reads it again or asks for its history while it does not change, and one
// that grows is read on from its checkpoint: the bytes parsed are those it
// gained. One still written to, and a quiet one that is its agent's live
// session, stay.
//
// What it costs when this fails: the worker holds every transcript it ever
// read, or reads a fleet's history back every few minutes, or a session
// resumed after a day is parsed from its first byte.
func TestAQuietTranscriptIsLetGoAndReadOnFromItsCheckpoint(t *testing.T) {
	t.Parallel()
	const files = 20
	dir, rows := isolate.TempDir(t), &asked{FactRows: &factfake.FactRows{}}
	var paths []string
	for i := range files {
		paths = append(paths, session(t, dir, fmt.Sprintf("s%d", i), 100, 200))
		if i > 0 { // s0 is written to now
			quiet(t, paths[i], time.Now())
		}
	}
	agents := []Agent{{Name: "builder-2", Folders: []string{dir}, Live: paths[1]}}
	f := keeping(t, rows, 0)
	round(t, f, agents)
	for i, p := range paths {
		if _, kept := f.cache.At(p); kept != (i < 2) {
			t.Errorf("s%d is kept: %v, want only the one written to and the live one kept", i, kept)
		}
	}
	parsed := f.cache.Parsed()
	rows.history.Store(0)
	for range 3 {
		round(t, f, agents)
	}
	if n, h := f.cache.Parsed()-parsed, rows.history.Load(); n != 0 || h != 0 {
		t.Errorf("3 passes over transcripts that did not change parsed %d bytes and asked for %d histories, want none", n, h)
	}

	gained := grows(t, paths[7], "s7", 2)
	round(t, f, agents)
	if n, h := f.cache.Parsed()-parsed, rows.history.Load(); n != gained || h != 1 {
		t.Errorf("a transcript let go of that grew %d bytes had %d parsed and %d histories asked, want the bytes it gained and one", gained, n, h)
	}
	if off, tokens, ok := held(t, rows, paths[7]); !ok || off != sizeOf(t, paths[7]) || tokens != 100+200+50+3*5 {
		t.Errorf("the record holds %d of %d bytes and %d tokens of it (held %v), want all and 365", off, sizeOf(t, paths[7]), tokens, ok)
	}
}

// A quiet transcript the record does not hold as far as it was read is
// kept: here what it gained within a minute of its last note, which is not
// noted yet.
//
// What it costs when this fails: what a session did in its last minute is
// read again from the checkpoint, or never, when its worker lets it go.
func TestAQuietTranscriptNotYetHeldToItsEndIsKept(t *testing.T) {
	t.Parallel()
	dir, rows := isolate.TempDir(t), &asked{FactRows: &factfake.FactRows{}}
	p := session(t, dir, "s1", 100)
	agents := []Agent{{Name: "builder-2", Folders: []string{dir}}}
	f := keeping(t, rows, 0)
	round(t, f, agents)
	grows(t, p, "s1", 1)
	round(t, f, agents)
	quiet(t, p, time.Now())
	round(t, f, agents)
	if at, kept := f.cache.At(p); !kept || at != sizeOf(t, p) {
		t.Errorf("the cache stands at %d of %d bytes (kept %v), want it kept at the end", at, sizeOf(t, p), kept)
	}
}

// What is kept of a fleet's transcripts stays under its bound in bytes
// while all of them are being written to, and a pass over them unchanged
// reads none of it again. Each that grows is read on from its checkpoint,
// so a bound far too small for the fleet costs no byte parsed twice.
//
// What it costs when this fails: the Engine's memory follows how many
// sessions a fleet had, 501 MB on one machine.
func TestWhatIsKeptOfTheTranscriptsStaysUnderItsBound(t *testing.T) {
	t.Parallel()
	const files, keep = 60, 100 << 10
	dir, rows := isolate.TempDir(t), &asked{FactRows: &factfake.FactRows{}}
	for i := range files {
		session(t, dir, fmt.Sprintf("s%d", i), 100)
	}
	agents := []Agent{{Name: "builder-2", Folders: []string{dir}}}
	all, f := keeping(t, &asked{FactRows: &factfake.FactRows{}}, 0), keeping(t, rows, keep)
	round(t, all, agents)
	if all.cache.Bytes() < 2*keep {
		t.Fatalf("the fleet's transcripts take %d bytes with no bound to speak of, too few to try one of %d", all.cache.Bytes(), keep)
	}
	round(t, f, agents)
	if n := f.cache.Bytes(); n > keep || n == 0 {
		t.Errorf("%d bytes kept, want some and %d at most", n, keep)
	}
	parsed := f.cache.Parsed()
	rows.history.Store(0)
	round(t, f, agents)
	if n, h := f.cache.Parsed()-parsed, rows.history.Load(); n != 0 || h != 0 {
		t.Errorf("a pass over transcripts that did not change parsed %d bytes and asked for %d histories, want none", n, h)
	}
	var gained int64
	for i := range files {
		id := fmt.Sprintf("s%d", i)
		gained += grows(t, filepath.Join(dir, id+".jsonl"), id, 1)
	}
	round(t, f, agents)
	if n := f.cache.Parsed() - parsed; n != gained {
		t.Errorf("transcripts that grew %d bytes had %d parsed", gained, n)
	}
	if n := f.cache.Bytes(); n > keep {
		t.Errorf("%d bytes kept once they all grew, want %d at most", n, keep)
	}
}
