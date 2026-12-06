package spool

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// state is a state folder of the test's own, skein's, and what is in it.
func state(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("XDG_STATE_HOME", dir)
	return filepath.Join(dir, "skein")
}

func exists(p string) bool { _, err := os.Lstat(p); return err == nil }

// Blobs are the machine's. The same bytes put
// by two projects are one blob at <state>/blobs/<aa>/<digest>, and no
// project gets a blobs folder of its own.
//
// What it costs when this fails: the same bytes are kept once per project,
// and erasure that removes one project's copy leaves the others.
func TestBlobsAreTheMachines(t *testing.T) {
	st := state(t)
	var digests []string
	for _, project := range []string{"acme", "other"} {
		if err := os.MkdirAll(filepath.Join(st, project, "events"), 0o700); err != nil {
			t.Fatal(err)
		}
		b, err := BlobsOf(hereDirs(t))
		if err != nil {
			t.Fatal(err)
		}
		d, err := b.Put([]byte("hello"))
		if err != nil {
			t.Fatal(err)
		}
		digests = append(digests, d)
	}
	if digests[0] != helloDigest || digests[1] != helloDigest {
		t.Fatalf("digests %v, want %s twice", digests, helloDigest)
	}
	if !exists(filepath.Join(st, "blobs", "2c", helloDigest)) {
		t.Errorf("the blob is not at <state>/blobs/2c/%s", helloDigest)
	}
	var files []string
	_ = filepath.WalkDir(st, func(p string, d os.DirEntry, _ error) error {
		if !d.IsDir() {
			files = append(files, p)
		}
		return nil
	})
	if len(files) != 1 {
		t.Errorf("two projects' same bytes made %d files, want 1: %v", len(files), files)
	}
	for _, project := range []string{"acme", "other"} {
		if exists(filepath.Join(st, project, "blobs")) {
			t.Errorf("project %s has a blobs folder", project)
		}
	}
}

// Blobs an older skein kept in a project's folder move into the
// machine's by re-hash. A blob whose bytes do not match its name is left and
// named, a name that is no digest is left and named, the project's emptied
// folders are removed, and a second run moves nothing. A project folder
// holding other things stays.
//
// What it costs when this fails: a tampered blob is moved in under a name it
// does not earn, and a read of that digest gets other bytes.
func TestProjectBlobsMoveToTheMachine(t *testing.T) {
	st := state(t)
	old := filepath.Join(st, "acme", "blobs")
	put := func(rel, content string) string {
		p := filepath.Join(old, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	good, other := Digest([]byte("hello")), Digest([]byte("world"))
	put(good[:2]+"/"+good, "hello")
	put(other[:2]+"/"+other, "world")
	tamperedName := Digest([]byte("tampered"))
	tampered := put(tamperedName[:2]+"/"+tamperedName, "tampered!")
	stray := put("notes.txt", "x")
	// the machine already holds one of them: the same bytes, a no-op
	m, err := BlobsOf(hereDirs(t))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.Put([]byte("hello")); err != nil {
		t.Fatal(err)
	}

	got, err := MoveProjectBlobs(hereDirs(t), "acme")
	if err != nil {
		t.Fatal(err)
	}
	if got.Moved != 2 {
		t.Errorf("moved %d, want 2", got.Moved)
	}
	want := []string{stray, tampered}
	slices.Sort(got.Left)
	slices.Sort(want)
	if !slices.Equal(got.Left, want) {
		t.Errorf("left %v, want %v", got.Left, want)
	}
	for _, d := range []string{good, other} {
		if b, err := m.Get(d); err != nil || Digest(b) != d {
			t.Errorf("blob %s in the machine's folder: %v", d, err)
		}
		if exists(filepath.Join(old, d[:2], d)) {
			t.Errorf("blob %s is still in the project's folder", d)
		}
	}
	if exists(filepath.Join(st, "blobs", tamperedName[:2], tamperedName)) {
		t.Error("the tampered blob was moved into the machine's folder")
	}
	if !exists(tampered) || !exists(stray) {
		t.Error("a blob left behind was removed")
	}

	again, err := MoveProjectBlobs(hereDirs(t), "acme")
	if err != nil || again.Moved != 0 || len(again.Left) != 2 {
		t.Errorf("a second run: %+v %v, want nothing moved and the same two left", again, err)
	}

	// with the two left ones gone, the folders go with them
	_ = os.Remove(tampered)
	_ = os.Remove(stray)
	if _, err := MoveProjectBlobs(hereDirs(t), "acme"); err != nil {
		t.Fatal(err)
	}
	if exists(old) || exists(filepath.Join(st, "acme")) {
		t.Error("the project's emptied blobs folder or project folder is still there")
	}

	// a project folder with its events in it stays; none at all is no error
	if err := os.MkdirAll(filepath.Join(st, "keep", "events"), 0o700); err != nil {
		t.Fatal(err)
	}
	put2 := filepath.Join(st, "keep", "blobs", good[:2])
	_ = os.MkdirAll(put2, 0o700)
	_ = os.WriteFile(filepath.Join(put2, good), []byte("hello"), 0o600)
	if r, err := MoveProjectBlobs(hereDirs(t), "keep"); err != nil || r.Moved != 1 || !exists(filepath.Join(st, "keep", "events")) {
		t.Errorf("a project with events: %+v %v", r, err)
	}
	if r, err := MoveProjectBlobs(hereDirs(t), "nobody"); err != nil || r.Moved != 0 {
		t.Errorf("a project with no blobs: %+v %v", r, err)
	}
}
