package spool

import (
	"bytes"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/iotest"
)

// blobs is a store under a state folder of the test's own, and that folder.
func blobs(t *testing.T) (Blobs, string) {
	t.Helper()
	state := t.TempDir()
	t.Setenv("XDG_STATE_HOME", state)
	b, err := BlobsOf(hereDirs(t))
	if err != nil {
		t.Fatal(err)
	}
	return b, filepath.Join(state, "skein", "blobs")
}

// helloDigest is sha256("hello"), as sha256sum prints it.
const helloDigest = "2cf24dba5fb0a30e26e83b2ac5b9e29e1b161e5c1fa7425e73043362938b9824"

// Put keeps bytes under their sha256 in
// <state>/blobs/<aa>/<digest>, 0600 in folders of 0700, and
// returns the digest; a second Put of the same bytes writes nothing; Get
// gives the bytes back and refuses a tampered blob, and a Put heals it. A
// digest that is not one, and one with no blob, are errors.
//
// What it costs when this fails: a message kept as a blob comes back as
// other bytes than were sent, or a crafted digest reads outside the
// folder.
func TestBlobStore(t *testing.T) {
	b, dir := blobs(t)
	digest, err := b.Put([]byte("hello"))
	if err != nil || digest != helloDigest {
		t.Fatalf("Put: %q %v, want %s", digest, err, helloDigest)
	}
	file := filepath.Join(dir, "2c", helloDigest)
	st, err := os.Stat(file)
	if err != nil || st.Mode().Perm() != 0o600 {
		t.Fatalf("the blob at %s: %v %v", file, st, err)
	}
	for _, d := range []string{dir, filepath.Dir(file)} {
		if s, err := os.Stat(d); err != nil || s.Mode().Perm() != 0o700 {
			t.Errorf("%s: %v %v, want a folder of 0700", d, s, err)
		}
	}

	again, err := b.Put([]byte("hello"))
	st2, _ := os.Stat(file)
	if err != nil || again != digest || !os.SameFile(st, st2) || !st2.ModTime().Equal(st.ModTime()) {
		t.Errorf("a second Put of the same bytes wrote again: %q %v", again, err)
	}
	if ents, _ := os.ReadDir(filepath.Dir(file)); len(ents) != 1 {
		t.Errorf("the blob's folder holds %d files, want the one blob", len(ents))
	}
	if got, err := b.Get(digest); err != nil || string(got) != "hello" {
		t.Errorf("Get: %q %v", got, err)
	}

	if err := os.WriteFile(file, []byte("hellp"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := b.Get(digest); !errors.Is(err, ErrBlobCorrupt) || got != nil {
		t.Errorf("a tampered blob was read: %q %v", got, err)
	}
	if _, err := b.Put([]byte("hello")); err != nil {
		t.Fatal(err)
	}
	if got, err := b.Get(digest); err != nil || string(got) != "hello" {
		t.Errorf("a Put after the tamper did not heal it: %q %v", got, err)
	}

	if d, err := b.Put(nil); err != nil || d != Digest(nil) {
		t.Errorf("an empty blob: %q %v", d, err)
	}
	if _, err := b.Get(strings.Repeat("0", 64)); !errors.Is(err, ErrNoBlob) {
		t.Errorf("a digest with no blob: %v", err)
	}
	for _, bad := range []string{"../../../etc/passwd", strings.ToUpper(helloDigest), helloDigest[:63], helloDigest + "0", ""} {
		if _, err := b.Get(bad); err == nil || errors.Is(err, ErrNoBlob) {
			t.Errorf("Get(%q) was looked up: %v", bad, err)
		}
	}
}

// A crash between writing a blob and naming it leaves no half blob.
// The write is stopped half way, as a crash would stop it: Put fails, and
// nothing is at the blob's name, so Get finds no blob rather than half of
// one. A temporary file a crash left behind is never read as the blob, and
// the next Put keeps it whole.
//
// What it costs when this fails: a reader takes half a message for the
// whole of it, with a digest that says it is.
func TestBlobAtomic(t *testing.T) {
	b, dir := blobs(t)
	data := []byte(strings.Repeat("a message of seven musts. ", 400))
	digest := Digest(data)
	file := filepath.Join(dir, digest[:2], digest)
	was := blobSource
	t.Cleanup(func() { blobSource = was })
	crash := errors.New("the process was killed")
	blobSource = func(data []byte) io.Reader {
		return io.MultiReader(bytes.NewReader(data[:len(data)/2]), iotest.ErrReader(crash))
	}
	if _, err := b.Put(data); !errors.Is(err, crash) {
		t.Fatalf("a Put cut off half way: %v", err)
	}
	if st, err := os.Stat(file); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("a partial blob is at its name: %d of %d bytes (%v)", sizeOf(st), len(data), err)
	}
	if got, err := b.Get(digest); !errors.Is(err, ErrNoBlob) {
		t.Errorf("Get after the cut-off write: %d bytes, %v, want no blob", len(got), err)
	}

	// a crash that left its temporary file, as a killed process does
	if err := os.WriteFile(filepath.Join(filepath.Dir(file), ".new-"+digest[:8]+"-123"), data[:10], 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Get(digest); !errors.Is(err, ErrNoBlob) {
		t.Errorf("a left temporary file was read as the blob: %v", err)
	}
	blobSource = was
	if d, err := b.Put(data); err != nil || d != digest {
		t.Fatalf("the next Put: %q %v", d, err)
	}
	if got, err := b.Get(digest); err != nil || len(got) != len(data) {
		t.Errorf("the next Put kept %d of %d bytes: %v", len(got), len(data), err)
	}
}

// A blob is written once, by go-files' write with NoReplace. A write
// at a blob's name that is taken is refused and the first bytes stay: the
// same bytes are no error, and other bytes there, which only Put's removal
// of a corrupt blob clears, are left as they are and read as corrupt.
//
// What it costs when this fails: a second writer replaces a blob a reader
// has open, or a Put racing another writes over the bytes it placed.
func TestBlobIsWrittenOnce(t *testing.T) {
	b, dir := blobs(t)
	if _, err := b.Put([]byte("hello")); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "2c", helloDigest)
	st, err := os.Stat(file)
	if err != nil {
		t.Fatal(err)
	}
	if err := b.place(file, helloDigest, []byte("hellp")); err != nil {
		t.Errorf("a second write at a kept blob's name: %v", err)
	}
	if got, _ := os.ReadFile(file); string(got) != "hello" { //nolint:gosec // the test's own temp folder
		t.Errorf("the second write replaced the blob: %q", got)
	}
	if st2, _ := os.Stat(file); !os.SameFile(st, st2) {
		t.Error("the second write put another file at the blob's name")
	}

	if err := os.WriteFile(file, []byte("hellp"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := b.place(file, helloDigest, []byte("hello")); !errors.Is(err, ErrBlobCorrupt) {
		t.Errorf("a write over other bytes at the name: %v, want them left and read as corrupt", err)
	}
	if got, _ := os.ReadFile(file); string(got) != "hellp" { //nolint:gosec // the test's own temp folder
		t.Errorf("a write replaced the bytes at the name: %q", got)
	}
}

func sizeOf(st fs.FileInfo) int64 {
	if st == nil {
		return 0
	}
	return st.Size()
}
