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

// What a feed says it keeps is about what the heap holds of it, within a factor of two: of many short
// sessions, and of fewer whose last reply is long and whose calls are many and partly unanswered.
//
// What it costs when this fails: a fleet's loop holds many times its bound of transcripts and says it is
// under it.
func TestWhatAFeedSaysItKeepsIsWhatTheHeapHolds(t *testing.T) { //nolint:paralleltest // serial: it reads the whole process's heap
	for name, c := range map[string]struct{ files, calls, text int }{"short sessions": {400, 2, 20}, "long ones": {100, 300, 12 << 10}} { //nolint:paralleltest // serial, as above
		t.Run(name, func(t *testing.T) {
			dir, feed := isolate.TempDir(t), NewFeed(&store{})
			var paths []string
			for i := range c.files {
				var b bytes.Buffer
				for k := range c.calls {
					fmt.Fprintf(&b, `{"type":"assistant","sessionId":"s%d","timestamp":"2026-10-21T12:00:00Z","message":{"id":"m%d","model":"claude-opus-5-5","content":[{"type":"text","text":"ok"},{"type":"tool_use","id":"t%d","name":"Bash","input":{"command":"go test ./internal/orders"}}]}}`+"\n", i, k, k)
					if k%4 != 0 {
						fmt.Fprintf(&b, `{"type":"user","sessionId":"s%d","timestamp":"2026-10-21T12:00:01Z","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"t%d","content":"ok"}]}}`+"\n", i, k)
					}
				}
				fmt.Fprintf(&b, `{"type":"assistant","sessionId":"s%d","timestamp":"2026-10-21T12:00:02Z","message":{"id":"last","model":"claude-opus-5-5","content":[{"type":"text","text":%q}]}}`+"\n", i, strings.Repeat("a", c.text))
				paths = append(paths, filepath.Join(dir, fmt.Sprintf("s%d.jsonl", i)))
				if err := os.WriteFile(paths[i], b.Bytes(), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			before := held()
			for _, p := range paths {
				if err := feed.Feed(p); err != nil {
					t.Fatal(err)
				}
			}
			is, says := held()-before, feed.Bytes()
			t.Logf("%d KB held, %d KB said", is>>10, says>>10)
			if says < is/2 || says > is*2 {
				t.Errorf("the feed says it keeps %d KB and the heap holds %d KB of it", says>>10, is>>10)
			}
			runtime.KeepAlive(feed)
		})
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
