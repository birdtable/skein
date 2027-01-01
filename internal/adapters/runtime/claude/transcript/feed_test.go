package transcript

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/tooling/isolate"
)

// A parser that sheds after every piece it reads gives the facts and the checkpoint of one that keeps
// all, wherever the pieces are cut, and holds no step, message, minute or start.
//
// What it costs when this fails: the record of a fleet's sessions, which the feed alone writes, misses
// a result whose call was shed, or a view that goes on from the feed's checkpoint counts a reply twice.
func TestAParserThatShedsGivesTheSameFactsAndCheckpoint(t *testing.T) {
	t.Parallel()
	cut := 0 // the fixtures read in more pieces than one
	for k, b := range fixtures(t) {
		path := written(t, b)
		all, shed := NewParser(path), NewParser(path)
		all.Emit()
		shed.Emit()
		pieces := 0
		for at := 0; at < len(b); pieces++ {
			// two lines and a part of the third, so a call and its result come apart
			n := at
			for range 2 {
				if i := bytes.IndexByte(b[n:], '\n'); i >= 0 {
					n += i + 1
				} else {
					n = len(b)
				}
			}
			n = min(n+9, len(b))
			for _, p := range []*Parser{all, shed} {
				if err := p.Feed(bytes.NewReader(b[at:n])); err != nil {
					t.Fatal(err)
				}
			}
			shed.Shed()
			if got, want := shed.Facts(), all.Facts(); !reflect.DeepEqual(got, want) {
				t.Fatalf("fixture %d, bytes %d to %d:\n got %+v\nwant %+v", k, at, n, got, want)
			}
			got, gotAt, gotErr := shed.Checkpoint()
			want, wantAt, wantErr := all.Checkpoint()
			if gotErr != nil || wantErr != nil || gotAt != wantAt || !bytes.Equal(got, want) {
				t.Fatalf("fixture %d at %d: a checkpoint at %d (%v), want %d (%v):\n got %s\nwant %s", k, n, gotAt, gotErr, wantAt, wantErr, got, want)
			}
			at = n
		}
		if pieces > 1 {
			cut++
		}
		f := shed.File()
		if n := len(f.Steps) + len(f.Sent) + len(f.Received) + len(f.Minutes) + len(f.Starts) + len(f.Compactions) + len(f.MCP); n != 0 {
			t.Errorf("fixture %d: %d parts held after Shed: %+v", k, n, f)
		}
	}
	if cut < 5 {
		t.Errorf("%d fixtures were read in more than one piece, want 5 or more", cut)
	}
}

// What a call was given is not kept with its target: a cache and a feed that read a session of long
// scripts, each with a short first line, hold a small part of what the scripts weigh.
//
// What it costs when this fails: a fleet's loop holds every script its agents ever ran, 176 MB of
// 501 on one machine.
func TestACallsScriptIsNotKeptWithItsTarget(t *testing.T) { //nolint:paralleltest // serial: it reads the whole process's heap
	const calls, script = 400, 16 << 10
	path := filepath.Join(isolate.TempDir(t), "s.jsonl")
	var b bytes.Buffer
	for i := range calls {
		in, err := json.Marshal(map[string]string{"command": fmt.Sprintf("cat > notes-%d.txt <<'E'\n", i) + strings.Repeat("a line\n", script/7)})
		if err != nil {
			t.Fatal(err)
		}
		fmt.Fprintf(&b, `{"type":"assistant","sessionId":"s1","timestamp":"2026-10-21T12:00:00Z","message":{"id":"m%d","model":"claude-opus-5-5","content":[{"type":"tool_use","id":"t%d","name":"Bash","input":%s}]}}`+"\n", i, i, in)
	}
	if err := os.WriteFile(path, b.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	b = bytes.Buffer{}
	cache, feed := NewCache(), NewFeed(&store{})
	for name, read := range map[string]func() error{
		"a cache": func() error { _, err := cache.Read(path); return err },
		"a feed":  func() error { return feed.Feed(path) },
	} {
		before := held()
		if err := read(); err != nil {
			t.Fatal(err)
		}
		if got := held() - before; got > calls*script/8 {
			t.Errorf("%s holds %d KB after %d scripts of %d KB", name, got>>10, calls, script>>10)
		} else {
			t.Logf("%s holds %d KB", name, got>>10)
		}
	}
	runtime.KeepAlive(cache)
	runtime.KeepAlive(feed)
}

// What a transcript gained within NoteEvery of its last note is noted when it is given again after
// that, though it gained nothing more, and once.
//
// What it costs when this fails: the last minute of a session that ended is not in the record until the
// worker restarts.
func TestAFeedNotesWhatAQuietTranscriptGainedLast(t *testing.T) {
	t.Parallel()
	line := []byte(`{"type":"user","timestamp":"2026-10-21T12:00:00Z","message":{"role":"user","content":"x"}}` + "\n")
	path, s, n := written(t, line), &store{}, int64(len(line))
	f := NewFeed(s)
	feed := func() {
		t.Helper()
		if err := f.Feed(path); err != nil {
			t.Fatal(err)
		}
	}
	feed()
	if err := os.WriteFile(path, append(line, line...), 0o600); err != nil {
		t.Fatal(err)
	}
	feed()
	feed()
	if len(s.notes) != 1 {
		t.Fatalf("noted %v within a minute, want the first read alone", s.notes)
	}
	f.c.files[path].noted = time.Now().Add(-NoteEvery)
	feed()
	f.c.files[path].noted = time.Now().Add(-NoteEvery)
	feed()
	if want := [][2]int64{{0, n}, {n, 2 * n}}; !reflect.DeepEqual(s.notes, want) {
		t.Errorf("noted %v, want %v", s.notes, want)
	}
}

// held is the bytes the heap holds once what nothing holds is gone.
func held() int64 {
	runtime.GC()
	runtime.GC()
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	return int64(m.HeapAlloc)
}
