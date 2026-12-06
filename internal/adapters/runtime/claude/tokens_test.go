package claude

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/birdtable/skein/internal/adapters/runtime/claude/transcript"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// The facts fixture: a session's transcript, and its one subagent's beside
// it in facts/subagents, as Claude keeps them.
const (
	tokensMain   = "transcript/testdata/facts.jsonl"
	tokensSub    = "transcript/testdata/facts/subagents/agent-a1.jsonl"
	factsSession = "5b0e8a52-6f1d-4c3e-9a77-1f2e3d4c5b6a"
)

// copyFile writes src's bytes to dst, making dst's folder.
func copyFile(t *testing.T, src, dst string) {
	t.Helper()
	b, err := os.ReadFile(src)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dst, b, 0o600); err != nil {
		t.Fatal(err)
	}
}

// Tokens is the sum of the usage lines of a session's transcript and of its
// subagents' files, one per API call: the main file's five calls (in 117,
// out 123, cache read 4900, cache write 260) and the subagent's two (55,
// 19, 300, 320). It finds the file by the session's id where the ref names
// no path, reads only what was appended on a second call through a cache,
// and is unread where a file is missing or a subagent's does not read.
//
// What it costs when this fails: a session that spent most of its tokens
// in subagents reads as cheap, or a missing transcript reads as 0 tokens
// spent rather than unread.
func TestTokens(t *testing.T) {
	t.Parallel()
	want := spec.Counts{In: 117 + 55, Out: 123 + 19, CacheRead: 4900 + 300, CacheWrite: 260 + 320, Read: true}

	t.Run("the transcript and its subagent", func(t *testing.T) {
		t.Parallel()
		if got := (&Claude{}).Tokens(t.Context(), spec.SessionRef{Transcript: tokensMain}); got != want {
			t.Errorf("Tokens = %v, want %v", got, want)
		}
	})

	t.Run("found by the session's id", func(t *testing.T) {
		t.Parallel()
		home := t.TempDir()
		dir := filepath.Join(home, "projects", "-acme-home-agents-builder-2")
		copyFile(t, tokensMain, filepath.Join(dir, factsSession+".jsonl"))
		copyFile(t, tokensSub, filepath.Join(dir, factsSession, "subagents", "agent-a1.jsonl"))
		c := &Claude{Homes: []Home{{Label: "main", Dir: home}}}
		if got := c.Tokens(t.Context(), spec.SessionRef{ID: factsSession}); got != want {
			t.Errorf("Tokens by id = %v, want %v", got, want)
		}
	})

	t.Run("a second call reads what was appended", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		path := filepath.Join(dir, factsSession+".jsonl")
		copyFile(t, tokensMain, path)
		copyFile(t, tokensSub, filepath.Join(dir, factsSession, "subagents", "agent-a1.jsonl"))
		cache := transcript.NewCache()
		c := &Claude{Transcripts: cache}
		ref := spec.SessionRef{Transcript: path}
		if got := c.Tokens(t.Context(), ref); got != want {
			t.Fatalf("Tokens = %v, want %v", got, want)
		}
		before := cache.Parsed()
		line := `{"type":"assistant","timestamp":"2026-10-21T15:00:00Z","sessionId":"` + factsSession + `","message":{"id":"msg_6","model":"claude-opus-5-5","role":"assistant","usage":{"input_tokens":4,"output_tokens":6,"cache_read_input_tokens":8,"cache_creation_input_tokens":2}}}` + "\n"
		f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.WriteString(line); err != nil {
			t.Fatal(err)
		}
		if err := f.Close(); err != nil {
			t.Fatal(err)
		}
		more := want
		more.In, more.Out, more.CacheRead, more.CacheWrite = want.In+4, want.Out+6, want.CacheRead+8, want.CacheWrite+2
		if got := c.Tokens(t.Context(), ref); got != more {
			t.Errorf("Tokens after an append = %v, want %v", got, more)
		}
		if read := cache.Parsed() - before; read != int64(len(line)) {
			t.Errorf("the second call parsed %d bytes, want the %d appended", read, len(line))
		}
	})

	t.Run("unread", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		path := filepath.Join(dir, factsSession+".jsonl")
		copyFile(t, tokensMain, path)
		subs := filepath.Join(dir, factsSession, "subagents")
		if err := os.MkdirAll(subs, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(filepath.Join(dir, "gone.jsonl"), filepath.Join(subs, "agent-b2.jsonl")); err != nil {
			t.Fatal(err)
		}
		for name, c := range map[string]struct {
			claude *Claude
			ref    spec.SessionRef
		}{
			"a file that is not there":          {&Claude{}, spec.SessionRef{Transcript: filepath.Join(dir, "none.jsonl")}},
			"an id no home holds":               {&Claude{Homes: []Home{{Label: "main", Dir: t.TempDir()}}}, spec.SessionRef{ID: factsSession}},
			"a subagent's file that won't read": {&Claude{}, spec.SessionRef{Transcript: path}},
		} {
			if got := c.claude.Tokens(t.Context(), c.ref); !got.Unread() {
				t.Errorf("%s: Tokens = %v, want unread", name, got)
			}
		}
	})
}
