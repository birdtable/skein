package spool

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

// saltState is a state folder of the test's own, and its salt's path.
func saltState(t *testing.T) string {
	t.Helper()
	state := t.TempDir()
	t.Setenv("XDG_STATE_HOME", state)
	p, err := SaltPath(hereDirs(t))
	if err != nil || p != filepath.Join(state, "skein", "record.salt") {
		t.Fatalf("the salt's path: %s %v", p, err)
	}
	return p
}

// The salt is made on first use in <state>/record.salt, 32
// bytes, mode 0600, and every call after gives the same bytes. Eight first
// calls at once agree on one salt, and two machines' salts differ.
//
// What it costs when this fails: other users of the machine read the salt,
// and a short prompt's digest is guessed back; or the salt changes and no
// digest joins the ones before it.
func TestSaltFile(t *testing.T) {
	p := saltState(t)
	if _, err := os.Stat(p); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("a salt before the first use: %v", err)
	}
	first, err := Salt(hereDirs(t))
	st, serr := os.Stat(p)
	if serr != nil || st.Mode().Perm() != 0o600 {
		t.Fatalf("the salt file %s: mode %v (%v), want 0600", p, modeOf(st), serr)
	}
	if err != nil || len(first) != SaltSize {
		t.Fatalf("the first Salt: %d bytes, %v", len(first), err)
	}
	again, err := Salt(hereDirs(t))
	if err != nil || !bytes.Equal(again, first) {
		t.Errorf("a second Salt gave other bytes: %v", err)
	}
	if st2, _ := os.Stat(p); !os.SameFile(st, st2) {
		t.Error("the second Salt made the file again")
	}
	if ents, _ := os.ReadDir(filepath.Dir(p)); len(ents) != 1 {
		t.Errorf("the state folder holds %d files, want the salt alone", len(ents))
	}

	// a machine of its own: eight first calls at once agree on one salt
	other := saltState(t)
	var wg sync.WaitGroup
	got := make([][]byte, 8)
	for i := range got {
		wg.Go(func() {
			b, err := Salt(hereDirs(t))
			if err != nil {
				t.Error(err)
			}
			got[i] = b
		})
	}
	wg.Wait()
	for i := range got {
		if !bytes.Equal(got[i], got[0]) {
			t.Fatalf("first calls at once gave call %d another salt than call 0", i)
		}
	}
	if bytes.Equal(got[0], first) {
		t.Error("two machines have the same salt")
	}
	if st, err := os.Stat(other); err != nil || st.Mode().Perm() != 0o600 {
		t.Errorf("the second machine's salt: %v %v", st, err)
	}
}

// An unreadable salt is an error the caller turns into unread: not an
// empty salt, not a new one. A file no one may read, one of the wrong
// length, one others may read and a folder at its name each give
// ErrSaltUnread with no bytes, and the file is left as it was.
//
// What it costs when this fails: digests are written unsalted, and a short
// prompt is guessed back from the record, or a new salt is made and no
// digest joins again.
func TestSaltUnreadable(t *testing.T) {
	// unread is what the caller writes: the digest, or unread
	unread := func(t *testing.T) (string, []byte) {
		t.Helper()
		b, err := Salt(hereDirs(t))
		if errors.Is(err, ErrSaltUnread) {
			if b != nil {
				t.Errorf("an unread salt came with %d bytes", len(b))
			}
			return "unread", nil
		}
		if err != nil {
			t.Fatalf("not an unread salt: %v", err)
		}
		return "digest", b
	}
	for _, c := range []struct {
		name string
		make func(p string) error
	}{
		{"no one may read it", func(p string) error {
			if os.Geteuid() == 0 {
				t.Skip("root reads a file of mode 0000")
			}
			return os.WriteFile(p, bytes.Repeat([]byte{7}, SaltSize), 0o000)
		}},
		{"the wrong length", func(p string) error { return os.WriteFile(p, []byte("short"), 0o600) }},
		{"empty", func(p string) error { return os.WriteFile(p, nil, 0o600) }},
		{"others may read it", func(p string) error {
			if err := os.WriteFile(p, bytes.Repeat([]byte{7}, SaltSize), 0o600); err != nil {
				return err
			}
			return os.Chmod(p, 0o644)
		}},
		{"a folder at its name", func(p string) error { return os.Mkdir(p, 0o700) }},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := saltState(t)
			if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := c.make(p); err != nil {
				t.Fatal(err)
			}
			before, _ := os.Lstat(p)
			if got, _ := unread(t); got != "unread" {
				t.Errorf("the caller writes %s, want unread", got)
			}
			if after, err := os.Lstat(p); err != nil || !os.SameFile(before, after) || after.Mode() != before.Mode() || after.Size() != before.Size() {
				t.Errorf("an unread salt was replaced: %v", err)
			}
		})
	}
}

func modeOf(st os.FileInfo) os.FileMode {
	if st == nil {
		return 0
	}
	return st.Mode().Perm()
}
