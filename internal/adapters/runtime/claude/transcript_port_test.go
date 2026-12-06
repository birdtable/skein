package claude

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/birdtable/skein/internal/adapters/runtime/claude/transcript"
	"github.com/birdtable/skein/internal/kernel/fact"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// noted is a store that keeps the last checkpoint the cache noted, as the
// index does between processes.
type noted struct {
	held fact.Held
	ok   bool
}

func (n *noted) Resume(context.Context, fact.FileID) (fact.Held, bool, error) {
	return n.held, n.ok, nil
}

func (n *noted) Note(_ fact.FileID, _ string, _, to int64, state []byte, _ fact.Facts) {
	n.held, n.ok = fact.Held{State: state, Offset: to}, true
}

func (*noted) Refused(fact.FileID) bool { return false }

func digestOf(b []byte) string {
	s := sha256.Sum256(b)
	return "sha256:" + hex.EncodeToString(s[:])
}

// The port says where a session's transcript is, as where.go lays it out,
// and the sha256 of its bytes up to the index's checkpoint: nothing before
// the index has read it, what the cache read once it has, and the same
// after the session appends, until the index reads on. A session no home
// holds is not found.
//
// What it costs when this fails: the record's transcript_digest names
// bytes the index never read, so a transcript compared against it later
// reads as changed when it only grew, or as the same when it was rewritten.
func TestTranscriptPort(t *testing.T) {
	t.Parallel()
	const session = "5b0e8a52-6f1d-4c3e-9a77-1f2e3d4c5b6a"
	home := Home{Label: "work", Dir: t.TempDir()}
	path := transcript.Path(home.Dir, "/acme-home/agents/hub", session)
	body, err := os.ReadFile(filepath.Join("transcript", "testdata", "hub.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, body, 0o600); err != nil {
		t.Fatal(err)
	}
	store := &noted{}
	port := TranscriptPort{Claude: &Claude{Homes: []Home{home}}, Store: store}
	ctx := context.Background()

	got, err := port.Transcript(ctx, session)
	if err != nil || got.Path != path || got.Read != 0 || got.Digest != digestOf(nil) {
		t.Fatalf("before the index reads it: %+v, %v; want %s, 0 read", got, err, path)
	}

	if _, err := transcript.NewCache().WithStore(store).Read(path); err != nil {
		t.Fatal(err)
	}
	read := store.held.Offset
	if !store.ok || read <= 0 {
		t.Fatalf("the cache noted no checkpoint: %+v", store)
	}
	got, err = port.Transcript(ctx, session)
	if err != nil || got.Read != read || got.Digest != digestOf(body[:read]) {
		t.Fatalf("at the checkpoint: %+v, %v; want %d read, %s", got, err, read, digestOf(body[:read]))
	}

	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString(`{"type": "summary", "summary": "after", "leafUuid": "y"}` + "\n"); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	after, err := port.Transcript(ctx, session)
	if err != nil || after.Read != read || after.Digest != got.Digest {
		t.Errorf("after an append the index has not read: %+v, %v; want the checkpoint's %+v", after, err, got)
	}

	if _, err := port.Transcript(ctx, "00000000-0000-4000-8000-000000000000"); !errors.Is(err, spec.ErrNoTranscript) {
		t.Errorf("a session no home holds: %v, want not found", err)
	}
}
