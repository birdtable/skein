package codex

// The Runtime port's Tokens and Transcript, answered from
// Codex's rollout: the JSONL file a session writes in its codex home,
// sessions/<year>/<month>/<day>/rollout-<time>-<session>.jsonl.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/birdtable/go-files/fileid"

	"github.com/birdtable/skein/internal/adapters/runtime/codex/transcript"
	"github.com/birdtable/skein/internal/kernel/fact"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// Rollouts is Codex's spec.TokenCounter and spec.Transcripter: a session's
// rollout in the agent's codex home, Home, and Store, the index's, for how
// far its checkpoint has read one. With no Home, no rollout is looked for:
// Tokens is unread and Transcript an error. A nil Store has read nothing.
type Rollouts struct {
	Home  string
	Store spec.TranscriptStore
}

var (
	_ spec.TokenCounter = Rollouts{}
	_ spec.Transcripter = Rollouts{}
)

// Tokens is what session used, as its rollout says: the sum of its
// token_count lines, each a model call's usage, a count told again with an
// unmoved running total counted once, as the rollout reader reads them.
// Codex counts the cached input inside its input: In leaves it out, as
// CacheRead holds it, and Codex has no cache write. The rollout is
// ref.Transcript, or the one Find gives for ref.ID. Counts are unread where
// no rollout is found or it does not read, never 0 (R5).
func (r Rollouts) Tokens(_ context.Context, ref spec.SessionRef) spec.Counts {
	path := ref.Transcript
	if path == "" {
		var err error
		if path, err = r.Find(ref.ID); err != nil {
			return spec.Counts{}
		}
	}
	f, err := os.Open(path) //nolint:gosec // a rollout the session's record or the codex home names
	if err != nil {
		return spec.Counts{}
	}
	defer func() { _ = f.Close() }() //nolint:errcheck // opened to read: its close changes nothing read
	got, err := transcript.Read(f)
	if err != nil {
		return spec.Counts{}
	}
	var sum spec.TranscriptTokens
	for _, c := range got.Facts.Calls {
		sum.Add(spec.TranscriptTokens{Input: c.In, Output: c.Out, CacheRead: c.CacheRead})
	}
	return spec.CountsOf(sum)
}

// Transcript is session's rollout and the sha256 of its bytes up to the
// index's checkpoint: what was appended since is not in the digest, so it
// names what the index read. A session with no rollout in the home is
// spec.ErrNoTranscript, unless the home could not be looked in.
func (r Rollouts) Transcript(ctx context.Context, session string) (spec.TranscriptAt, error) {
	path, err := r.Find(session)
	if err != nil {
		return spec.TranscriptAt{}, err
	}
	f, err := os.Open(path) //nolint:gosec // a rollout Find found under the codex home
	if errors.Is(err, os.ErrNotExist) {
		return spec.TranscriptAt{}, fmt.Errorf("%w of session %s: %s went as it was read", spec.ErrNoTranscript, session, path)
	}
	if err != nil {
		return spec.TranscriptAt{}, err
	}
	defer func() { _ = f.Close() }() //nolint:errcheck // opened to read: its close changes nothing read
	read, err := r.checkpoint(ctx, f)
	if err != nil {
		return spec.TranscriptAt{}, fmt.Errorf("how far the index read %s: %w", path, err)
	}
	h := sha256.New()
	if _, err := io.Copy(h, io.NewSectionReader(f, 0, read)); err != nil {
		return spec.TranscriptAt{}, err
	}
	return spec.TranscriptAt{Path: path, Read: read, Digest: "sha256:" + hex.EncodeToString(h.Sum(nil))}, nil
}

// Find is the path of session's rollout in the home, the newest where a
// resumed session left more than one. A session with none is
// spec.ErrNoTranscript; an id that is no file name, or a home that can't be
// named, is another error.
func (r Rollouts) Find(session string) (string, error) {
	if session == "" || strings.ContainsAny(session, `/\*?[]`) || session == "." || session == ".." {
		return "", fmt.Errorf("a session id that names no rollout: %q", session)
	}
	home, err := r.home()
	if err != nil {
		return "", err
	}
	found, err := filepath.Glob(filepath.Join(home, "sessions", "*", "*", "*", "rollout-*-"+session+".jsonl"))
	if err != nil {
		return "", err
	}
	if len(found) == 0 {
		return "", fmt.Errorf("%w of session %s in %s", spec.ErrNoTranscript, session, home)
	}
	return slices.Max(found), nil
}

// home is the codex home rollouts are under, Home: the caller names it
// from the folders skein was handed, as it names CODEX_HOME for a start.
func (r Rollouts) home() (string, error) {
	if r.Home == "" {
		return "", errors.New("no codex home was named to look for a rollout in")
	}
	return r.Home, nil
}

// checkpoint is the offset the index's checkpoint of f stands at, no
// further than f now ends; 0 for a file it holds none of.
func (r Rollouts) checkpoint(ctx context.Context, f *os.File) (int64, error) {
	if r.Store == nil {
		return 0, nil
	}
	st, err := f.Stat()
	if err != nil {
		return 0, err
	}
	key, err := fileid.Of(f)
	if err != nil {
		return 0, err
	}
	id, err := fact.Identify(key.Dev, key.Ino, f, st.Size())
	if err != nil {
		return 0, err
	}
	held, ok, err := r.Store.Resume(ctx, id)
	if err != nil || !ok {
		return 0, err
	}
	return min(max(held.Offset, 0), st.Size()), nil
}
