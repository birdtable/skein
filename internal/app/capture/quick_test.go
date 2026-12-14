package capture

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/adapters/runtime/claude/transcript"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/spec/factfake"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// looking is the runtime's transcripts, each look at a file or folder
// counted: a folder listed, each file the listing gives, a stat, a file's
// key and a file the cache is given.
type looking struct {
	spec.TranscriptReader
	looks *atomic.Int64
	given *sync.Map // each path the cache was given, and how often
}

func (l looking) List(dirs []string) (main, subs []spec.TranscriptEntry, err error) {
	main, subs, err = l.TranscriptReader.List(dirs)
	l.looks.Add(int64(len(dirs) + len(main) + len(subs)))
	return main, subs, err
}

func (l looking) Stat(path string) (spec.TranscriptEntry, error) {
	l.looks.Add(1)
	return l.TranscriptReader.Stat(path)
}

func (l looking) NewCache(store spec.TranscriptStore) spec.TranscriptCache {
	return lookingCache{l.TranscriptReader.NewCache(store), l}
}

type lookingCache struct {
	spec.TranscriptCache
	l looking
}

func (c lookingCache) Read(path string) (*spec.TranscriptFile, error) {
	c.l.looks.Add(1)
	n, _ := c.l.given.LoadOrStore(path, new(atomic.Int64))
	n.(*atomic.Int64).Add(1) //nolint:forcetypeassert // the map holds only these
	return c.TranscriptCache.Read(path)
}

// given is how often the cache was given the file at path.
func (l looking) givenTimes(path string) int64 {
	n, ok := l.given.Load(path)
	if !ok {
		return 0
	}
	return n.(*atomic.Int64).Load() //nolint:forcetypeassert // the map holds only these
}

// subagent writes a subagent's transcript, named name, of session in
// folder sub, with the session's id as Claude writes it.
func subagent(t *testing.T, sub, name, session string, spends ...int) string {
	t.Helper()
	if err := os.MkdirAll(sub, 0o700); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(sub, name+".jsonl")
	appendReplies(t, p, session, 0, spends...)
	return p
}

// quiet makes the transcript at p last written two days before now.
func quiet(t *testing.T, p string, now time.Time) {
	t.Helper()
	if err := os.Chtimes(p, now.AddDate(0, 0, -2), now.AddDate(0, 0, -2)); err != nil {
		t.Fatal(err)
	}
}

// fleetOf is a folder of kept quiet sessions, each with a subagent, and
// one live session, read by a Feed whose looks are counted: its looks over a
// round between full passes in which the live session wrote a reply.
func fleetOf(t *testing.T, kept int) int64 {
	t.Helper()
	dir, rows := isolate.TempDir(t), &factfake.FactRows{}
	now := time.Now()
	for i := range kept {
		id := fmt.Sprintf("old-%d", i)
		quiet(t, session(t, dir, id, 1_000), now)
		quiet(t, subagent(t, filepath.Join(dir, id, "subagents"), "agent-"+id, id, 500), now)
	}
	live := session(t, dir, "live", 2_000)
	looks := &atomic.Int64{}
	rd := looking{transcript.Reader{}, looks, &sync.Map{}}
	f := New(t.Context(), Options{Project: "tidy", Rows: rows, Reader: rd, Machine: "box", After: time.Hour,
		Bound: func() time.Duration { return time.Minute }, Now: func() time.Time { return now }})
	agents := []Agent{{Name: "builder", Folders: []string{dir}, Live: live}}
	f.Round(t.Context(), agents) // the full pass
	appendReplies(t, live, "live", 1, 3_000)
	looks.Store(0)
	if out := f.Round(t.Context(), agents); len(out) != 0 {
		t.Fatalf("the round left unread: %v", out)
	}
	// the cache notes a file that goes on growing once a minute: given it, it reads the reply
	if n := rd.givenTimes(live); n != 2 {
		t.Errorf("with %d kept, the cache was given the live session %d times in two rounds, want 2", kept, n)
	}
	return looks.Load()
}

// A round between full passes looks at as many files and folders with ten
// quiet sessions kept as with five hundred: the agent's folder, its live
// session and what it wrote, and nothing kept.
//
// What it costs when this fails: every round of the Engine's worker looks
// at every transcript the runtime keeps, and its cost grows with history
// until the worker is the machine's load.
func TestARoundsLooksDoNotGrowWithTheTranscriptsKept(t *testing.T) {
	t.Parallel()
	small, large := fleetOf(t, 10), fleetOf(t, 500)
	if small != large || small > 4 {
		t.Errorf("a round looked %d times with 10 sessions kept and %d with 500, want the same few", small, large)
	}
}

// Between full passes, a new subagent of a session written in the last
// HotFor is found and fed, and so is a session started since the last
// round; a quiet session written again waits for the next full pass.
//
// What it costs when this fails: a new session's or subagent's spend waits
// for a full pass or is never read, and a budget reads short.
func TestARoundBetweenFullPassesFindsNewSessionsAndSubagents(t *testing.T) {
	t.Parallel()
	dir, rows := isolate.TempDir(t), &factfake.FactRows{}
	now := time.Now()
	old := session(t, dir, "old", 1_000)
	quiet(t, old, now)
	session(t, dir, "hot", 1_000)
	sub := filepath.Join(dir, "hot", "subagents")
	subagent(t, sub, "agent-1", "hot", 100)
	clock := now
	rd := looking{transcript.Reader{}, &atomic.Int64{}, &sync.Map{}}
	f := New(t.Context(), Options{Project: "tidy", Rows: rows, Reader: rd, Machine: "box", After: time.Hour,
		Bound: func() time.Duration { return time.Minute }, Now: func() time.Time { return clock }})
	agents := []Agent{{Name: "builder", Folders: []string{dir}}}
	tokens := func(p string, want int64, when string) {
		t.Helper()
		if _, got, ok := held(t, rows, p); !ok || got != want {
			t.Errorf("%s %s: %d tokens (held %v), want %d", filepath.Base(p), when, got, ok, want)
		}
	}
	f.Round(t.Context(), agents)
	second := subagent(t, sub, "agent-2", "hot", 200)
	f.Round(t.Context(), agents)
	tokens(second, 205, "a hot session's new subagent, a round later")
	added := session(t, dir, "new", 4_000)
	// the folder's time moved, whatever the tick of its file system
	if err := os.Chtimes(dir, now.Add(time.Minute), now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	f.Round(t.Context(), agents)
	tokens(added, 4_005, "a session started since the last round, a round later")
	// the cache notes a file that goes on growing once a minute: what it is given is what it reads
	appendReplies(t, old, "old", 1, 7_000)
	quiet(t, old, now)
	was := rd.givenTimes(old)
	f.Round(t.Context(), agents)
	if n := rd.givenTimes(old) - was; n != 0 {
		t.Errorf("a quiet session written again was given to the cache %d times before the full pass, want 0", n)
	}
	clock = now.Add(FullEvery)
	f.Round(t.Context(), agents)
	if n := rd.givenTimes(old) - was; n != 1 {
		t.Errorf("a quiet session written again was given to the cache %d times by the full pass, want 1", n)
	}
}
