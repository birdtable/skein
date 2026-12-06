package codex

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/birdtable/skein/internal/kernel/fact"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// rolloutFixture is the rollout reader's fixture: one session, its token
// counts, and a last line with no newline yet.
const rolloutFixture = "transcript/testdata/rollout.jsonl"

// homeWithRollout is a codex home holding the fixture as its session's
// rollout, where Codex lays one out, and the fixture's bytes, session id
// and path.
func homeWithRollout(t *testing.T) (home string, src []byte, session, path string) {
	t.Helper()
	src, err := os.ReadFile(rolloutFixture)
	if err != nil {
		t.Fatal(err)
	}
	var meta struct {
		Payload struct {
			ID string `json:"id"`
		} `json:"payload"`
	}
	if err := json.Unmarshal(src[:bytes.IndexByte(src, '\n')], &meta); err != nil || meta.Payload.ID == "" {
		t.Fatalf("the fixture's first line names no session: %v", err)
	}
	home = isolate.TempDir(t)
	dir := filepath.Join(home, "sessions", "2026", "12", "04")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	path = filepath.Join(dir, "rollout-2026-12-04T07-00-00-"+meta.Payload.ID+".jsonl")
	if err := os.WriteFile(path, src, 0o600); err != nil {
		t.Fatal(err)
	}
	return home, src, meta.Payload.ID, path
}

// summed is the sum of src's whole token_count lines, read here apart from
// the rollout reader: each line's last_token_usage, a line whose running
// total has not moved since the last counted once, and a line with no info
// not at all. Codex's input holds its cached input, which In leaves out.
func summed(t *testing.T, src []byte) (spec.Counts, int) {
	t.Helper()
	type usage struct {
		Input  int64 `json:"input_tokens"`
		Cached int64 `json:"cached_input_tokens"`
		Output int64 `json:"output_tokens"`
	}
	var sum spec.TranscriptTokens
	var last usage
	lines := 0
	for len(src) > 0 {
		i := bytes.IndexByte(src, '\n')
		if i < 0 {
			break // the line still being written
		}
		var l struct {
			Type    string `json:"type"`
			Payload struct {
				Type string `json:"type"`
				Info *struct {
					Total usage `json:"total_token_usage"`
					Last  usage `json:"last_token_usage"`
				} `json:"info"`
			} `json:"payload"`
		}
		line := src[:i]
		src = src[i+1:]
		if json.Unmarshal(line, &l) != nil || l.Type != "event_msg" || l.Payload.Type != "token_count" {
			continue
		}
		lines++
		if l.Payload.Info == nil || l.Payload.Info.Total == last {
			continue
		}
		last = l.Payload.Info.Total
		u := l.Payload.Info.Last
		sum.Add(spec.TranscriptTokens{Input: u.Input - u.Cached, Output: u.Output, CacheRead: u.Cached})
	}
	// the calls' usage adds up to the running total the last one told
	if sum.Input != last.Input-last.Cached || sum.Output != last.Output || sum.CacheRead != last.Cached {
		t.Fatalf("the fixture's calls sum to %+v, its running total is %+v", sum, last)
	}
	return spec.CountsOf(sum), lines
}

// Tokens on the fixture rollout is the sum of its token_count lines,
// found in the codex home by the session's id or named by its record's
// path, and a rollout that is not there is unread, never 0 (R5): a
// session that names none, an id the home holds no rollout of, and a path
// whose file has gone.
//
// What it costs when this fails: a Codex session's spend is counted
// twice, or a session whose rollout skein could not read is shown having
// spent nothing, and its cost leaves the fleet's total unseen.
func TestTokens(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	home, src, session, path := homeWithRollout(t)
	want, lines := summed(t, src)
	if lines != 4 || want.In == 0 || want.Out == 0 || want.CacheRead == 0 {
		t.Fatalf("the fixture's %d token_count lines sum to %v; want 4 lines and no count 0", lines, want)
	}
	r := Rollouts{Home: home}
	for name, ref := range map[string]spec.SessionRef{
		"by id":   {Runtime: "codex", ID: session},
		"by path": {Runtime: "codex", ID: session, Transcript: path},
	} {
		if got := r.Tokens(ctx, ref); got != want {
			t.Errorf("%s: Tokens %v, want %v, the sum of the token_count lines", name, got, want)
		}
	}
	if got := spec.TokensOf(ctx, fakeRuntime{Rollouts: r}, spec.SessionRef{ID: session}); got != want {
		t.Errorf("through the port: %v, want %v", got, want)
	}

	gone := filepath.Join(isolate.TempDir(t), "rollout-gone.jsonl")
	for name, ref := range map[string]spec.SessionRef{
		"no session":           {Runtime: "codex"},
		"a session without":    {Runtime: "codex", ID: "0199a213-0000-7000-8000-000000000000"},
		"a path that has gone": {Runtime: "codex", ID: session, Transcript: gone},
		"an id that is a glob": {Runtime: "codex", ID: "*"},
	} {
		if got := r.Tokens(ctx, ref); !got.Unread() {
			t.Errorf("%s: Tokens %v, want unread, never 0", name, got)
		}
	}
	if got := (Rollouts{Home: filepath.Join(home, "none")}).Tokens(ctx, spec.SessionRef{ID: session}); !got.Unread() {
		t.Errorf("a home with no sessions folder: Tokens %v, want unread", got)
	}
	if got := (Rollouts{}).Tokens(ctx, spec.SessionRef{ID: session}); !got.Unread() {
		t.Errorf("no home named: Tokens %v, want unread", got)
	}
}

// fakeRuntime is a spec.Runtime whose Tokens is Rollouts': only Tokens is
// called.
type fakeRuntime struct {
	spec.Runtime
	Rollouts
}

// held is a store whose checkpoint of every file stands at offset.
type held struct {
	offset int64
	ok     bool
}

func (h held) Resume(context.Context, fact.FileID) (fact.Held, bool, error) {
	return fact.Held{Offset: h.offset}, h.ok, nil
}

func (held) Note(fact.FileID, string, int64, int64, []byte, fact.Facts) {}

func (held) Refused(fact.FileID) bool { return false }

func digest(b []byte) string {
	s := sha256.Sum256(b)
	return "sha256:" + hex.EncodeToString(s[:])
}

// Transcript is the session's rollout in the codex home and the sha256 of
// its bytes up to the index's checkpoint: none before the index has read
// it, the bytes to the checkpoint once it has, and no further than the
// file ends. A session with no rollout is spec.ErrNoTranscript; an id that
// names no file is another error, never a glob over the home.
//
// What it costs when this fails: the record's transcript_digest names bytes
// the index never read, so a rollout compared against it later reads as
// changed when it only grew.
func TestTranscript(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	home, src, session, path := homeWithRollout(t)
	for _, c := range []struct {
		store spec.TranscriptStore
		read  int64
	}{
		{nil, 0},
		{held{offset: 100, ok: false}, 0},
		{held{offset: 100, ok: true}, 100},
		{held{offset: int64(len(src)) + 50, ok: true}, int64(len(src))},
	} {
		got, err := Rollouts{Home: home, Store: c.store}.Transcript(ctx, session)
		if err != nil {
			t.Fatal(err)
		}
		if want := (spec.TranscriptAt{Path: path, Read: c.read, Digest: digest(src[:c.read])}); got != want {
			t.Errorf("store %+v: %+v, want %+v", c.store, got, want)
		}
	}
	if _, err := (Rollouts{Home: home}).Transcript(ctx, "0199a213-0000-7000-8000-000000000000"); !errors.Is(err, spec.ErrNoTranscript) {
		t.Errorf("a session with no rollout: %v, want ErrNoTranscript", err)
	}
	for _, id := range []string{"", "*", "../x", ".."} {
		if _, err := (Rollouts{Home: home}).Transcript(ctx, id); err == nil || errors.Is(err, spec.ErrNoTranscript) {
			t.Errorf("id %q: %v, want an error that is not ErrNoTranscript", id, err)
		}
	}
	if _, err := (Rollouts{}).Transcript(ctx, session); err == nil || errors.Is(err, spec.ErrNoTranscript) {
		t.Errorf("no home named: %v, want an error that is not ErrNoTranscript", err)
	}
}
