package claude

// The Runtime port's transcript: where a session's
// transcript lives and a digest of what the index has read of it, for the
// record's transcript_path and transcript_digest.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/birdtable/go-files/fileid"

	"github.com/birdtable/skein/internal/kernel/fact"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// TranscriptPort is Claude's spec.Transcripter: Claude's homes say where a
// session's transcript is, projects/<the folder's name>/<session>.jsonl as
// where.go lays it out, and Store, the index's, how far its checkpoint has
// read it. A nil Store has read nothing.
type TranscriptPort struct {
	Claude *Claude
	Store  spec.TranscriptStore
}

var _ spec.Transcripter = TranscriptPort{}

// Transcript is session's transcript in the first home that holds it, and
// the sha256 of its bytes up to the checkpoint: what was appended since is
// not in the digest, so it names what the index read. A session no home
// holds is spec.ErrNoTranscript, unless a home could not be looked in.
func (p TranscriptPort) Transcript(ctx context.Context, session string) (spec.TranscriptAt, error) {
	var homes []Home
	if p.Claude != nil {
		homes = p.Claude.Homes
	}
	found, unread := Find(homes, session)
	if len(found) == 0 {
		if len(unread) > 0 {
			return spec.TranscriptAt{}, fmt.Errorf("the transcript of %s could not be looked for: %s", session, strings.Join(unread, "; "))
		}
		return spec.TranscriptAt{}, fmt.Errorf("%w of session %s in any home", spec.ErrNoTranscript, session)
	}
	path := found[0].Path
	f, err := os.Open(path) //nolint:gosec // a transcript Find found under a config home
	if errors.Is(err, os.ErrNotExist) {
		return spec.TranscriptAt{}, fmt.Errorf("%w of session %s: %s went as it was read", spec.ErrNoTranscript, session, path)
	}
	if err != nil {
		return spec.TranscriptAt{}, err
	}
	defer func() { _ = f.Close() }() //nolint:errcheck // opened to read: its close changes nothing read
	read, err := p.checkpoint(ctx, f)
	if err != nil {
		return spec.TranscriptAt{}, fmt.Errorf("how far the index read %s: %w", path, err)
	}
	h := sha256.New()
	if _, err := io.Copy(h, io.NewSectionReader(f, 0, read)); err != nil {
		return spec.TranscriptAt{}, err
	}
	return spec.TranscriptAt{Path: path, Read: read, Digest: "sha256:" + hex.EncodeToString(h.Sum(nil))}, nil
}

// checkpoint is the offset the index's checkpoint of f stands at, no
// further than f now ends; 0 for a file it holds none of.
func (p TranscriptPort) checkpoint(ctx context.Context, f *os.File) (int64, error) {
	if p.Store == nil {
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
	held, ok, err := p.Store.Resume(ctx, id)
	if err != nil || !ok {
		return 0, err
	}
	return min(max(held.Offset, 0), st.Size()), nil
}
