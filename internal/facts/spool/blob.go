package spool

// The spool's blobs: a payload part too large for a spool line is kept
// whole, content-addressed, in the machine's blobs folder, <state>/blobs,
// beside the ledger and the store, as
// <sha256[:2]>/<sha256>. The same bytes from two projects are one blob. A blob is written to a temporary
// name in its own folder and linked into place by go-files' write, which
// never replaces a blob (NoReplace), so a reader never meets half of one,
// and the same bytes are written once. A read hashes what it
// read again and refuses bytes that are not the blob asked for. This file
// is the one writer of that folder.

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"

	fwrite "github.com/birdtable/go-files/write"

	"github.com/birdtable/skein/internal/kernel/paths"
)

// ErrBlobCorrupt is a blob whose bytes do not hash to its name.
var ErrBlobCorrupt = errors.New("the blob's bytes do not hash to its name")

// ErrNoBlob is a digest no blob is kept for.
var ErrNoBlob = errors.New("no blob is kept for it")

// Blobs is the machine's blob store: <state>/blobs.
type Blobs struct{ dir string }

// BlobsOf is the machine's blob store under d's state folder: <state>/blobs. It takes no project,
// for a blob is named by its bytes and two projects' same bytes are one.
func BlobsOf(d paths.Dirs) (Blobs, error) {
	if d.State == "" {
		return Blobs{}, errNoState
	}
	return Blobs{dir: filepath.Join(d.State, "blobs")}, nil
}

// Digest is the name a blob of data is kept under: its sha256, in hex.
func Digest(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// path is where digest's blob lives, or an error for a name that is not a
// sha256 in lower-case hex, so no digest reaches outside the folder.
func (b Blobs) path(digest string) (string, error) {
	if len(digest) != sha256.Size*2 {
		return "", fmt.Errorf("%q is not a sha256 digest", digest)
	}
	for _, r := range digest {
		if (r < '0' || r > '9') && (r < 'a' || r > 'f') {
			return "", fmt.Errorf("%q is not a sha256 digest", digest)
		}
	}
	return filepath.Join(b.dir, digest[:2], digest), nil
}

// blobSource is what Put writes for data: a seam for the tests, which stop
// it part of the way through, as a crash would.
var blobSource = func(data []byte) io.Reader { return bytes.NewReader(data) }

// Put keeps data and returns its digest. A blob already kept with these
// bytes is not written again, and a write never replaces one (go-files'
// NoReplace): of two Puts of the same bytes at once one places the
// blob and the other finds it there. One kept whose bytes no longer hash to
// its name is removed first, then written again like any other.
func (b Blobs) Put(data []byte) (string, error) {
	digest := Digest(data)
	final, err := b.path(digest)
	if err != nil {
		return "", err
	}
	_, err = b.Get(digest)
	switch {
	case err == nil:
		return digest, nil
	case errors.Is(err, ErrBlobCorrupt):
		if err := os.Remove(final); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return "", err
		}
	}
	if err := mkdirs(filepath.Dir(b.dir), filepath.Dir(final)); err != nil {
		return "", err
	}
	return digest, b.place(final, digest, data)
}

// place writes data at final, the name of digest's blob, through a temp file
// in its folder, flushed and linked into place, so a reader never meets half
// a blob and a power cut leaves none or the whole. A blob another Put placed
// first is kept, and is no error when it holds these bytes.
func (b Blobs) place(final, digest string, data []byte) error {
	err := fwrite.FileFrom(final, blobSource(data), fwrite.NoReplace())
	if errors.Is(err, fs.ErrExist) {
		_, err = b.Get(digest)
	}
	return err
}

// Get is the blob kept under digest, hashed again as it is read: bytes that
// do not hash to digest are refused with ErrBlobCorrupt, and a digest with
// no blob is ErrNoBlob.
func (b Blobs) Get(digest string) ([]byte, error) {
	p, err := b.path(digest)
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(p) //nolint:gosec // a path made from a checked digest under skein's own state
	if errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("blob %s: %w", digest, ErrNoBlob)
	}
	if err != nil {
		return nil, err
	}
	if got := Digest(data); got != digest {
		return nil, fmt.Errorf("blob %s holds %d bytes that hash to %s: %w", digest, len(data), got, ErrBlobCorrupt)
	}
	return data, nil
}

// Moved is what MoveProjectBlobs did: how many blobs it moved into the
// machine's folder, and the paths it left in the project's, each one a file
// whose bytes do not hash to its name or that is no blob's name at all.
type Moved struct {
	Moved int
	Left  []string
}

// MoveProjectBlobs moves the blobs an older skein kept in project's folder,
// <state>/<project>/blobs, into the machine's. Each is hashed again: bytes
// that match their name are put in the machine's folder (a blob already
// there is the same bytes, so that is no write) and the old file is
// removed; bytes that do not, and files that are not named as a blob, stay
// where they are and are named in Left. The emptied folders, the project's
// own when nothing else is in it, are removed. A second run finds nothing
// to move.
func MoveProjectBlobs(d paths.Dirs, project string) (Moved, error) {
	var m Moved
	events, err := Dir(d, project)
	if err != nil {
		return m, err
	}
	old := filepath.Join(filepath.Dir(events), "blobs")
	machine, err := BlobsOf(d)
	if err != nil {
		return m, err
	}
	tops, err := os.ReadDir(old)
	if errors.Is(err, fs.ErrNotExist) {
		return m, nil
	}
	if err != nil {
		return m, err
	}
	for _, top := range tops {
		p := filepath.Join(old, top.Name())
		if !top.IsDir() {
			m.Left = append(m.Left, p)
			continue
		}
		files, err := os.ReadDir(p)
		if err != nil {
			return m, err
		}
		for _, f := range files {
			fp := filepath.Join(p, f.Name())
			ok, err := machine.take(fp, top.Name(), f)
			if err != nil {
				return m, err
			}
			if ok {
				m.Moved++
			} else {
				m.Left = append(m.Left, fp)
			}
		}
	}
	removeEmpty(old)
	_ = os.Remove(filepath.Dir(old)) // the project's folder, only if nothing else is in it
	return m, nil
}

// take moves the file at p, in the folder named aa, into b when it is a
// regular file named as a blob whose bytes hash to its name. It says whether
// it moved; a file it does not take is left where it is.
func (b Blobs) take(p, aa string, e fs.DirEntry) (bool, error) {
	digest := e.Name()
	if _, err := b.path(digest); err != nil || !e.Type().IsRegular() || digest[:2] != aa {
		return false, nil //nolint:nilerr // a name that is no blob's is left, not an error
	}
	data, err := os.ReadFile(p) //nolint:gosec // a path under skein's own state, named as a digest
	if err != nil {
		return false, err
	}
	if Digest(data) != digest {
		return false, nil
	}
	if _, err := b.Put(data); err != nil {
		return false, err
	}
	return true, os.Remove(p)
}

// removeEmpty removes dir's empty folders, deepest first, and dir itself
// when it ends up empty. A folder with anything in it stays.
func removeEmpty(dir string) {
	ents, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range ents {
		if e.IsDir() {
			removeEmpty(filepath.Join(dir, e.Name()))
		}
	}
	_ = os.Remove(dir) // fails, and is right to, on a folder still holding a file
}
