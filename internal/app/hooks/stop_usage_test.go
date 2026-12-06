package hooks

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/birdtable/skein/internal/adapters/runtime/claude/transcript"
	"github.com/birdtable/skein/internal/facts/spool"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// stopLine is the spool line Record writes for a Stop event whose payload
// names the transcript at path, and Record's error.
func stopLine(t *testing.T, path string) (spool.Event, error) {
	t.Helper()
	var got []spool.Event
	d := Deps{Runtime: "rt", Env: Env{Project: "acme", Agent: "builder-2"},
		Record: func(_ paths.Dirs, e spool.Event) error { got = append(got, e); return nil }}
	err := Record(context.Background(), spec.Event{Kind: EvStop, Session: "s1", Transcript: path, Background: 0}, d)
	if len(got) != 1 {
		t.Fatalf("Record wrote %d lines for one Stop, err %v", len(got), err)
	}
	return got[0], err
}

// A Stop event carries the four token counts of its transcript's last
// reply, read from the tail with the build's transcript reader: the last
// turn's, not the first's, and not a subagent's line written after it
// (G-021).
//
// What it costs when this fails: a session's token history ends where
// Claude cleans its transcripts, or the spool keeps the wrong turn's counts.
func TestStopCarriesUsage(t *testing.T) { //nolint:paralleltest // serial: it wires the build's transcript reader, which spec holds for the process
	defer spec.RegisterTranscripts(transcript.Reader{})()
	l, err := stopLine(t, filepath.Join("testdata", "stop", "transcript.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]any{"input": int64(7), "output": int64(300), "cache_read": int64(2000), "cache_write": int64(60)}
	got, ok := l.Data[usageKey].(map[string]any)
	if !ok || len(got) != len(want) {
		t.Fatalf("the Stop line's usage is %#v, want %v", l.Data[usageKey], want)
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("usage %s = %v, want %v (the last turn's)", k, got[k], v)
		}
	}
	if l.Data["background_tasks"] != 0 {
		t.Errorf("the Stop line lost its other data: %v", l.Data)
	}
}

// panics is a transcript reader whose tail read panics.
type panics struct{ spec.TranscriptReader }

func (panics) ReadTail(string, bool) (spec.TranscriptTail, error) { panic("a tail read that panics") }

// A Stop whose transcript cannot be read, for any reason, is still written,
// with its other data and no counts, never zeros, and Record returns no
// error, so the hook exits 0 (R9): no transcript named, none wired, a
// missing file, a file with no reply, a torn one, and a reader that panics.
//
// What it costs when this fails: a Stop is lost or the session's hook exits
// non-zero because a transcript was being cleaned, or a turn records 0 tokens
// it never counted.
func TestStopUsageFailsOpen(t *testing.T) { //nolint:paralleltest // serial: it wires the build's transcript reader, which spec holds for the process
	dir := t.TempDir()
	noReply, torn := filepath.Join(dir, "no-reply.jsonl"), filepath.Join(dir, "torn.jsonl")
	if err := os.WriteFile(noReply, []byte(`{"type":"user","timestamp":"2026-11-03T09:00:00.000Z","message":{"role":"user","content":"hi"}}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(torn, []byte("{\"type\":\"assistant\",\"message\":{\"usage\":\n\x00\xff\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct { //nolint:paralleltest // serial: each case wires the build's transcript reader in turn
		name   string
		reader spec.TranscriptReader
		path   string
	}{
		{"no transcript named", transcript.Reader{}, ""},
		{"no reader wired", nil, filepath.Join("testdata", "stop", "transcript.jsonl")},
		{"a missing file", transcript.Reader{}, filepath.Join(dir, "gone.jsonl")},
		{"a file with no reply", transcript.Reader{}, noReply},
		{"a torn file", transcript.Reader{}, torn},
		{"a reader that panics", panics{}, filepath.Join("testdata", "stop", "transcript.jsonl")},
	} {
		t.Run(c.name, func(t *testing.T) {
			defer spec.RegisterTranscripts(c.reader)()
			l, err := stopLine(t, c.path)
			if err != nil {
				t.Errorf("Record returned %v: a hook that only records exits 0", err)
			}
			if u, ok := l.Data[usageKey]; ok {
				t.Errorf("the Stop line carries usage %v from a transcript that was not read", u)
			}
			if l.Data["background_tasks"] != 0 {
				t.Errorf("the Stop line lost its other data: %v", l.Data)
			}
		})
	}
}
