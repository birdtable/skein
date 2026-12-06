package transcript

import (
	"bytes"
	"encoding/json"
	"os"
	"slices"
	"testing"
)

const (
	fixture = "testdata/rollout.jsonl"
	golden  = "testdata/rollout.golden"
)

// The fixture rollout reads as the golden facts: one session, its one
// prompt, a call per token_count whose total moved (the same total told
// again, and a count with no info, make none), each tool call joined to
// its output, the compaction, and End before the last line, which has no
// newline yet. A line of a kind the reader does not know, a payload kind
// it does not know, and a line that is not a rollout line each land in
// Native by kind and place, and a kind it knows that says nothing the
// index keeps lands nowhere. SKEIN_GOLDEN=write writes the golden again.
//
// What it costs when this fails: a Codex session's spend or its tool calls
// are counted twice or not at all, or a line kind a newer Codex writes is
// dropped and nobody sees it was there.
func TestRollout(t *testing.T) {
	t.Parallel()
	src, err := os.ReadFile(fixture)
	if err != nil {
		t.Fatal(err)
	}
	r, err := Read(bytes.NewReader(src))
	if err != nil {
		t.Fatal(err)
	}
	got, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	got = append(got, '\n')
	if os.Getenv("SKEIN_GOLDEN") == "write" {
		if err := os.WriteFile(golden, got, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Errorf("the facts differ from %s:\n%s", golden, got)
	}

	kinds := make([]string, 0, len(r.Native))
	for _, n := range r.Native {
		kinds = append(kinds, n.Kind)
		if n.Offset < 0 || n.Offset+n.Bytes > r.End || src[n.Offset+n.Bytes-1] != '\n' {
			t.Errorf("native %+v is not a whole line before End %d", n, r.End)
		}
	}
	if want := []string{"event_msg/exec_command_begin", "ghost_snapshot", Malformed}; !slices.Equal(kinds, want) {
		t.Errorf("native kinds %q, want %q", kinds, want)
	}
	if last := bytes.LastIndexByte(src, '\n') + 1; r.End != int64(last) {
		t.Errorf("End %d, want %d, before the line with no newline", r.End, last)
	}
	f := r.Facts
	if len(f.Sessions) != 1 || len(f.Prompts) != 1 || len(f.Calls) != 2 || len(f.Actions) != 2 || len(f.Compactions) != 1 {
		t.Errorf("sessions %d, prompts %d, calls %d, actions %d, compactions %d; want 1, 1, 2, 2, 1",
			len(f.Sessions), len(f.Prompts), len(f.Calls), len(f.Actions), len(f.Compactions))
	}
	for _, a := range f.Actions {
		if a.ResultOffset == nil || a.EndedAt.IsZero() {
			t.Errorf("action %s has no end", a.ID)
		}
	}
	for _, s := range [][]byte{[]byte("What is acme?"), []byte("README"), []byte("made-up project")} {
		if bytes.Contains(got, s) {
			t.Errorf("the facts hold text Codex wrote: %q", s)
		}
	}
}

// Read takes any bytes without a panic, never reads past them, and each
// Native is a whole line before End.
//
// What it costs when this fails: a rollout a newer Codex writes stops the
// feeder, or a line is read from the middle of another.
func FuzzRead(f *testing.F) {
	if src, err := os.ReadFile(fixture); err == nil {
		f.Add(src)
	}
	f.Add([]byte("{\"type\":\"event_msg\",\"payload\":{\"type\":\"token_count\",\"info\":null}}\n"))
	f.Add([]byte("\n\n{}\n"))
	f.Fuzz(func(t *testing.T, src []byte) {
		r, err := Read(bytes.NewReader(src))
		if err != nil {
			t.Fatal(err)
		}
		if r.End < 0 || r.End > int64(len(src)) {
			t.Fatalf("End %d past %d bytes", r.End, len(src))
		}
		for _, n := range r.Native {
			if n.Offset < 0 || n.Bytes <= 0 || n.Offset+n.Bytes > r.End || src[n.Offset+n.Bytes-1] != '\n' {
				t.Fatalf("native %+v is not a whole line before End %d", n, r.End)
			}
		}
	})
}
