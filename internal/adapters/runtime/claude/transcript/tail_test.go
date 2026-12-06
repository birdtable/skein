package transcript

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// whole is what a Parser reading all of b says a tail should.
func whole(b []byte) Tail {
	p := NewParser("x")
	_ = p.Feed(bytes.NewReader(b)) //nolint:errcheck // a bytes.Reader does not fail
	f := p.File()
	c, ok := f.Context(time.Now().Add(time.Hour))
	return Tail{Last: f.Last, Context: c, HasContext: ok, Mode: f.Mode}
}

func tailOf(t *testing.T, b []byte, chunk int64) Tail {
	t.Helper()
	path := filepath.Join(t.TempDir(), "s.jsonl")
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
	tl, err := readTail(path, true, chunk)
	if err != nil {
		t.Fatal(err)
	}
	return tl
}

func same(a, b Tail) bool {
	return a.Last.Equal(b.Last) && a.Context == b.Context && a.HasContext == b.HasContext && a.Mode == b.Mode
}

// A transcript's tail, read from its end back, says what reading
// all of it says: its last line's time, the context at its last
// main-thread reply and the newest permission mode. It holds for every
// prefix of the fixture, each a transcript as it stood while written, a
// last line with no newline still being written, and at every chunk size,
// so a line cut by a chunk's edge is still one line.
//
// What it costs when this fails: status shows a context that is not the
// session's, or none, where a whole read would show it.
func TestATranscriptsTailSaysWhatItsWholeSays(t *testing.T) {
	all, err := os.ReadFile("testdata/hub.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	extra := `{"type":"user","timestamp":"2026-10-21T12:59:00Z","permissionMode":"acceptEdits","message":{"role":"user","content":"go"}}` + "\n" +
		`{"type":"assistant","timestamp":"2026-10-21T13:00:00Z","isSidechain":true,"message":{"id":"side","model":"claude-opus-5-5","role":"assistant","usage":{"input_tokens":7}}}` + "\n" +
		`{"type":"user","timestamp":"2026-10-21T13:01:00Z","isSidechain":true,"permissionMode":"plan","message":{"role":"user","content":"sub"}}` + "\n" +
		`{"type":"assistant","timestamp":"2026-10-21T13:02:00Z","message":{"id":"m","model":"claude-opus-5-5","role":"assistant","usage":{"input_tokens":9`
	all = append(all, extra...)
	cuts := []int{len(all)}
	for i, c := range all {
		if c == '\n' {
			cuts = append(cuts, i+1, i)
		}
	}
	for _, chunk := range []int64{1, 13, 4096, TailChunk} {
		for _, n := range cuts {
			b := all[:n]
			if got, want := tailOf(t, b, chunk), whole(b); !same(got, want) || !got.Done {
				t.Fatalf("chunk %d, the first %d bytes: tail %+v, whole %+v", chunk, n, got, want)
			}
		}
	}
}

// A line past MaxLine is skipped from the end back as the Parser
// skips it, so the reply before it is the one read, and a file of nothing
// but a line still being written holds no reply.
//
// What it costs when this fails: a pasted image after a session's last
// reply leaves its context unread, or reads half a line.
//
// Under the race detector it reads in TailChunk alone: a 4 KB chunk is
// a thousand reads of the long line, 26 s there.
func TestATailSkipsALongLineAsTheParserDoes(t *testing.T) {
	var b bytes.Buffer
	b.WriteString(`{"type":"assistant","timestamp":"2026-10-21T12:00:00Z","message":{"id":"a","model":"claude-opus-5-5","role":"assistant","usage":{"input_tokens":5,"cache_read_input_tokens":6}}}` + "\n")
	b.WriteString(`{"type":"assistant","timestamp":"2026-10-21T12:01:00Z","message":{"id":"b","model":"claude-opus-5-5","role":"assistant","usage":{"input_tokens":1},"content":"`)
	b.Write(bytes.Repeat([]byte("x"), MaxLine+10))
	b.WriteString("\"}}\n")
	b.WriteString(`{"type":"user","timestamp":"2026-10-21T12:02:00Z","message":{"role":"user","content":"after"}}` + "\n")
	chunks := []int64{4096, TailChunk}
	if raceOn {
		chunks = chunks[1:]
	}
	for _, chunk := range chunks {
		got, want := tailOf(t, b.Bytes(), chunk), whole(b.Bytes())
		if !same(got, want) || got.Context != 11 {
			t.Errorf("chunk %d: tail %+v, whole %+v, want context 11", chunk, got, want)
		}
	}
	if got := tailOf(t, []byte(`{"type":"assistant","timestamp":"2026-10-21T12:00:00Z"`), 7); got.HasContext || !got.Last.IsZero() || !got.Done {
		t.Errorf("a line still being written read as %+v", got)
	}
}

// The case this was built for: the context of a 700 MB transcript is read
// in no more than 1 MB of it, from its end, where status parsed it from
// byte 0 on every run.
//
// What it costs when this fails: status takes seconds per agent, and the
// view as long, on a fleet whose lead has run for weeks.
func TestATailReadsAMegabyteOfA700MBTranscript(t *testing.T) {
	path := filepath.Join(t.TempDir(), "big.jsonl")
	end := strings.Repeat(`{"type":"user","timestamp":"2026-10-21T12:00:00Z","message":{"role":"user","content":[{"type":"tool_result","content":"`+strings.Repeat("y", 900)+`"}]}}`+"\n", 100)
	end = `{"type":"user","timestamp":"2026-10-21T11:59:00Z","permissionMode":"bypassPermissions","message":{"role":"user","content":"go"}}` + "\n" +
		`{"type":"assistant","timestamp":"2026-10-21T12:00:00Z","message":{"id":"a","model":"claude-opus-5-5","role":"assistant","usage":{"input_tokens":3,"cache_read_input_tokens":120000,"cache_creation_input_tokens":400}}}` + "\n" + end
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	// the first 700 MB a hole: the file is that long, and holds no more
	// than the test wrote on any disk that keeps holes
	size := int64(700 << 20)
	if _, err := f.WriteAt([]byte("\n"+end), size-int64(len(end))-1); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	got, err := ReadTail(path, true)
	if err != nil {
		t.Fatal(err)
	}
	if !got.HasContext || got.Context != 120403 || got.Mode != "bypassPermissions" || !got.Done {
		t.Errorf("tail %+v, want context 120403 in bypassPermissions", got)
	}
	if got.Read > 1<<20 {
		t.Errorf("read %d bytes of a 700 MB transcript, want at most 1 MB", got.Read)
	}
}
