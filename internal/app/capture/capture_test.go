package capture

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/go-files/fileid"

	"github.com/birdtable/skein/internal/adapters/runtime/claude/transcript"
	transcriptfact "github.com/birdtable/skein/internal/kernel/fact"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/spec/factfake"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// session writes the transcript of session in dir, one reply a minute spending the tokens given,
// and returns its path.
func session(t *testing.T, dir, id string, spends ...int) string {
	t.Helper()
	p := filepath.Join(dir, id+".jsonl")
	appendReplies(t, p, id, 0, spends...)
	return p
}

// appendReplies adds replies to the transcript at p, numbered from first.
func appendReplies(t *testing.T, p, id string, first int, spends ...int) {
	t.Helper()
	var b strings.Builder
	at := time.Date(2026, 12, 9, 6, 0, 0, 0, time.UTC)
	for i, s := range spends {
		fmt.Fprintf(&b, `{"sessionId":%q,"type":"assistant","timestamp":%q,"message":{"id":"m%d","role":"assistant","model":"claude-opus-5-5","content":[{"type":"text","text":"ok"}],"usage":{"input_tokens":%d,"output_tokens":5,"cache_read_input_tokens":0,"cache_creation_input_tokens":0}}}`+"\n",
			id, at.Add(time.Duration(first+i)*time.Minute).Format(time.RFC3339), first+i, s)
	}
	f, err := os.OpenFile(p, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := f.WriteString(b.String()); err != nil {
		t.Fatal(err)
	}
}

// feed is a Feed of tidy's record in rows, its pass bounded by bound on a clock that moves step at each reading.
func feed(t *testing.T, rows spec.FactRows, bound, step time.Duration) *Feed {
	t.Helper()
	now := time.Date(2026, 12, 9, 7, 0, 0, 0, time.UTC)
	return New(t.Context(), Options{Project: "tidy", Rows: rows, Reader: transcript.Reader{}, Machine: "box", After: time.Hour,
		Bound: func() time.Duration { return bound },
		Now:   func() time.Time { now = now.Add(step); return now }})
}

// held is what the record holds of the file at p: where it stopped reading and the tokens of its calls.
func held(t *testing.T, rows spec.FactRows, p string) (offset, tokens int64, ok bool) {
	t.Helper()
	f, err := os.Open(p)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	k, err := fileid.Of(f)
	if err != nil {
		t.Fatal(err)
	}
	st, _ := f.Stat()
	id, err := transcriptfact.Identify(k.Dev, k.Ino, f, st.Size())
	if err != nil {
		t.Fatal(err)
	}
	id.Machine = "box"
	h, ok, err := rows.FactsHeld(t.Context(), "tidy", id, spec.FactRead{Format: transcript.Reader{}.CheckpointVersion(), Steps: 10, Messages: 10})
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range h.Past.Minutes {
		tokens += m.In + m.Out + m.CacheWrite
	}
	return h.Offset, tokens, ok
}

// A session's replies become the record's calls in one round, with no view and no command run; a
// worker that restarts goes on from where the record stopped, parsing only what the file gained,
// and feeding a file twice leaves its tokens as they were, never counted twice.
//
// What it costs when this fails: an item's budget warning is read from a spend that is zero, or
// doubled, or from a transcript parsed from its start every night.
func TestARepliesAreFedInOneRoundAndAFedFileIsNotCountedTwice(t *testing.T) {
	t.Parallel()
	dir, rows := isolate.TempDir(t), &factfake.FactRows{}
	agents := []Agent{{Name: "builder", Folders: []string{dir}}}
	p := session(t, dir, "s1", 40_000, 50_000)
	if lines := feed(t, rows, time.Minute, time.Millisecond).Round(t.Context(), agents); len(lines) != 0 {
		t.Fatalf("a pass over a readable folder says %q", lines)
	}
	off, tokens, ok := held(t, rows, p)
	if st, _ := os.Stat(p); !ok || off != st.Size() || tokens != 90_010 {
		t.Fatalf("the record holds %d of %d bytes and %d tokens (held %v), want the whole file and 90010", off, st.Size(), tokens, ok)
	}
	// the worker restarts, and its first pass feeds the same file again: nothing changes
	feed(t, rows, time.Minute, time.Millisecond).Round(t.Context(), agents)
	if _, again, _ := held(t, rows, p); again != tokens {
		t.Errorf("a file fed twice holds %d tokens, want %d", again, tokens)
	}
	// the transcript grows: the next pass adds its gain only
	appendReplies(t, p, "s1", 2, 5_000)
	f := feed(t, rows, time.Minute, time.Millisecond)
	f.Round(t.Context(), agents)
	st, _ := os.Stat(p)
	if off, grown, _ := held(t, rows, p); off != st.Size() || grown != tokens+5_005 {
		t.Errorf("after one more reply the record holds %d bytes and %d tokens, want %d and %d", off, grown, st.Size(), tokens+5_005)
	}
}

// A session in no folder the round was handed gets no row, and nothing of it is guessed to be an
// agent's.
//
// What it costs when this fails: a session of another fleet or another tool is spent on an agent's
// item.
func TestASessionInNoAgentsFolderIsLeftUnattributed(t *testing.T) {
	t.Parallel()
	mine, other, rows := isolate.TempDir(t), isolate.TempDir(t), &factfake.FactRows{}
	session(t, mine, "s1", 1_000)
	stray := session(t, other, "s9", 70_000)
	feed(t, rows, time.Minute, time.Millisecond).Round(t.Context(), []Agent{{Name: "builder", Folders: []string{mine}}})
	if _, _, ok := held(t, rows, stray); ok {
		t.Error("a session in a folder no agent holds has rows in the record")
	}
}

// A backlog larger than a pass's bound is read over several rounds, newest first, and each round
// ends at its bound and says what waits.
//
// What it costs when this fails: the first round after an upgrade parses every transcript there is
// and holds the worker with it, or a backlog is dropped.
func TestABacklogOverTheBoundIsFedOverSeveralRounds(t *testing.T) {
	t.Parallel()
	dir, rows := isolate.TempDir(t), &factfake.FactRows{}
	var paths []string
	for i := range 6 {
		p := session(t, dir, fmt.Sprintf("s%d", i), 1_000)
		at := time.Now().Add(-time.Duration(i) * time.Hour)
		if err := os.Chtimes(p, at, at); err != nil {
			t.Fatal(err)
		}
		paths = append(paths, p)
	}
	// the clock moves a second at each reading and a pass reads for 4 s: a few files a pass
	f := feed(t, rows, 4*time.Second, time.Second)
	agents := []Agent{{Name: "builder", Folders: []string{dir}}}
	lines := f.Round(t.Context(), agents)
	if _, _, ok := held(t, rows, paths[0]); !ok {
		t.Error("the newest transcript was not fed in the first round")
	}
	if _, _, ok := held(t, rows, paths[5]); ok || len(lines) != 1 || !strings.Contains(lines[0], "wait for the next round") {
		t.Errorf("the oldest was fed in the first round (%v) or the pass said %q", ok, lines)
	}
	for range 6 {
		lines = f.Round(t.Context(), agents)
	}
	for _, p := range paths {
		if _, tokens, ok := held(t, rows, p); !ok || tokens != 1_005 {
			t.Errorf("%s holds %d tokens (held %v) after the backlog's rounds, want 1005", filepath.Base(p), tokens, ok)
		}
	}
	if len(lines) != 0 {
		t.Errorf("a pass with nothing left says %q", lines)
	}
}

// A file that cannot be read is named, counted past the first few, and never stops the pass.
//
// What it costs when this fails: one unreadable transcript silences every agent's budget, or the
// guard reads 0 for a spend it never saw.
func TestAFileThatCannotBeReadIsNamedAndTheRestAreFed(t *testing.T) {
	t.Parallel()
	dir, rows := isolate.TempDir(t), &factfake.FactRows{}
	bad := session(t, dir, "bad", 1_000)
	if err := os.Chmod(bad, 0); err != nil {
		t.Fatal(err)
	}
	good := session(t, dir, "good", 2_000)
	lines := feed(t, rows, time.Minute, time.Millisecond).Round(t.Context(), []Agent{{Name: "builder", Folders: []string{dir}}})
	if len(lines) != 1 || !strings.Contains(lines[0], "1 transcript(s) could not be read") || !strings.Contains(lines[0], "bad.jsonl") {
		t.Errorf("the pass says %q, want the one file named", lines)
	}
	if _, tokens, ok := held(t, rows, good); !ok || tokens != 2_005 {
		t.Errorf("the readable file holds %d tokens (held %v) after a pass past an unreadable one, want 2005", tokens, ok)
	}
}

// slow is a record that does not answer until its caller gives up.
type slow struct{ spec.FactRows }

func (slow) PutFacts(ctx context.Context, _ string, _ []spec.FactNote, _ []spec.FactSweep) (spec.FactRound, error) {
	<-ctx.Done()
	return spec.FactRound{}, errors.Join(errors.New("the Engine's socket did not answer"), ctx.Err())
}

// A record that does not answer holds the pass for its bound and no longer, and the pass says the
// calls were not put, so the guard reads them unread.
//
// What it costs when this fails: a slow Engine door holds the worker's round, and with it the
// watch, for as long as the door is slow.
func TestARecordThatDoesNotAnswerHoldsThePassForItsBoundOnly(t *testing.T) {
	t.Parallel()
	dir := isolate.TempDir(t)
	session(t, dir, "s1", 1_000)
	lines := feed(t, slow{&factfake.FactRows{}}, 200*time.Millisecond, time.Millisecond).Round(t.Context(), []Agent{{Name: "builder", Folders: []string{dir}}})
	if len(lines) == 0 || !strings.Contains(lines[len(lines)-1], "were not put in the record") {
		t.Errorf("the pass says %q, want that the calls were not put", lines)
	}
}

// dropFirst is a record that refuses the first note put to it, as one held at another offset does.
type dropFirst struct {
	spec.FactRows
	dropped bool
}

func (d *dropFirst) PutFacts(ctx context.Context, project string, notes []spec.FactNote, sweeps []spec.FactSweep) (spec.FactRound, error) {
	if d.dropped || len(notes) == 0 {
		return d.FactRows.PutFacts(ctx, project, notes, sweeps)
	}
	d.dropped = true
	var r spec.FactRound
	for _, n := range notes {
		r.Refused = append(r.Refused, spec.FactRefused{ID: n.ID})
	}
	return r, nil
}

// A note the record refused is read again from where the record holds the file on the next pass,
// though the file has not changed since.
//
// What it costs when this fails: a file whose first note was refused is never fed until it grows,
// and its spend is short for as long as it is quiet.
func TestARefusedNoteIsFedAgainWithTheFileUnchanged(t *testing.T) {
	t.Parallel()
	dir, rows := isolate.TempDir(t), &dropFirst{FactRows: &factfake.FactRows{}}
	p := session(t, dir, "s1", 40_000, 50_000)
	f := feed(t, rows, time.Minute, time.Millisecond)
	agents := []Agent{{Name: "builder", Folders: []string{dir}}}
	f.Round(t.Context(), agents)
	if _, _, ok := held(t, rows, p); ok {
		t.Fatal("the record holds a file whose note it refused")
	}
	f.Round(t.Context(), agents)
	if _, tokens, ok := held(t, rows, p); !ok || tokens != 90_010 {
		t.Errorf("after the next pass the record holds %d tokens (held %v), want 90010", tokens, ok)
	}
}

// Two agents that share a folder both keep their files' rows over several passes: one sweep names
// every agent's files.
//
// What it costs when this fails: a pass of one agent drops the rows of the file another agent's
// folder holds, and its spend reads short.
func TestAgentsSharingAFolderKeepEachOthersRows(t *testing.T) {
	t.Parallel()
	shared, own, rows := isolate.TempDir(t), isolate.TempDir(t), &factfake.FactRows{}
	a := session(t, shared, "sa", 1_000)
	b := session(t, own, "sb", 2_000)
	agents := []Agent{{Name: "one", Folders: []string{shared}}, {Name: "two", Folders: []string{shared, own}}}
	f := feed(t, rows, time.Minute, time.Millisecond)
	for range 3 {
		f.Round(t.Context(), agents)
	}
	for p, want := range map[string]int64{a: 1_005, b: 2_005} {
		if _, tokens, ok := held(t, rows, p); !ok || tokens != want {
			t.Errorf("%s holds %d tokens (held %v), want %d", filepath.Base(p), tokens, ok, want)
		}
	}
}

// entering is a record whose put says it has begun, then waits for its context as a slow door does.
type entering struct {
	spec.FactRows
	began chan struct{}
}

func (e entering) PutFacts(ctx context.Context, p string, n []spec.FactNote, s []spec.FactSweep) (spec.FactRound, error) {
	close(e.began)
	return slow{e.FactRows}.PutFacts(ctx, p, n, s)
}

// While one agent's put is slow, what status reads of the same record and the feed's own lookups
// answer at once, and the pass is held to its bound: the feed holds no lock a reader needs and
// does not run on the reader's goroutine.
//
// What it costs when this fails: a slow put holds `skein status` and the view for as long as the
// door is slow, though the guard only needs the put to give up at its bound.
func TestASlowPutDoesNotHoldWhatReadsTheRecord(t *testing.T) {
	t.Parallel()
	dir, bound := isolate.TempDir(t), 300*time.Millisecond
	p := session(t, dir, "s1", 1_000)
	rows := entering{&factfake.FactRows{}, make(chan struct{})}
	f := New(t.Context(), Options{Project: "tidy", Rows: rows, Reader: transcript.Reader{}, Machine: "box", After: time.Hour,
		Bound: func() time.Duration { return bound }, Now: time.Now})
	done := make(chan []string, 1)
	go func() { done <- f.Round(t.Context(), []Agent{{Name: "builder", Folders: []string{dir}}}) }()
	<-rows.began
	answered := make(chan struct{})
	go func() {
		f.resolve("s1")           // the feeder's lookup of a session's owner
		held(t, rows.FactRows, p) // status's read of the record
		close(answered)
	}()
	select {
	case <-answered:
	case <-time.After(bound / 2): // the put gives up at bound: a reader that waits that long was held
		t.Fatal("a reader of the record waited behind the slow put")
	}
	select {
	case lines := <-done:
		if len(lines) == 0 || !strings.Contains(lines[len(lines)-1], "were not put in the record") {
			t.Errorf("the pass says %q, want that the calls were not put", lines)
		}
	case <-time.After(10 * bound):
		t.Fatal("the pass is held past its bound")
	}
}
