package spool

// The record's salt: a hash class needs a salt that is the
// same on a machine, so its digests join, and secret from the record, so a
// short prompt cannot be guessed back from its digest. It is 32 random
// bytes in <state>/record.salt, made on first use with mode 0600, and never
// exported or part of the config version. A salt that can't be read
// is an error, never an empty or a new one: the caller writes unread, as a
// digest under another salt would join nothing.

import (
	"crypto/rand"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	fwrite "github.com/birdtable/go-files/write"

	"github.com/birdtable/skein/internal/kernel/paths"
)

// SaltSize is the salt's length in bytes.
const SaltSize = 32

// ErrSaltUnread is a salt that is there and can't be used: unreadable, not
// SaltSize bytes, or readable by others than its owner. The caller turns it
// into unread.
var ErrSaltUnread = errors.New("the record's salt can't be read")

// SaltPath is the machine's salt file under d's state folder:
// <state>/record.salt.
func SaltPath(d paths.Dirs) (string, error) {
	if d.State == "" {
		return "", errNoState
	}
	return filepath.Join(d.State, "record.salt"), nil
}

// Salt is the machine's salt, made the first time it is asked for. Every
// call after gives the same bytes; a salt already there is never written
// over, so digests keep joining. Two first calls at once agree on one salt.
func Salt(d paths.Dirs) ([]byte, error) {
	p, err := SaltPath(d)
	if err != nil {
		return nil, err
	}
	b, err := readSalt(p)
	if !errors.Is(err, fs.ErrNotExist) {
		return b, err
	}
	if err := makeSalt(p); err != nil {
		return nil, err
	}
	return readSalt(p)
}

// readSalt is the salt at p, or ErrSaltUnread for one that can't be used.
// A missing file is fs.ErrNotExist, the one case Salt makes it.
func readSalt(p string) ([]byte, error) {
	st, err := os.Lstat(p)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	if err != nil {
		return nil, fmt.Errorf("%s: %w: %w", p, ErrSaltUnread, err)
	}
	if !st.Mode().IsRegular() {
		return nil, fmt.Errorf("%s is %s, not a file: %w", p, st.Mode().Type(), ErrSaltUnread)
	}
	if perm := st.Mode().Perm(); perm&0o077 != 0 {
		return nil, fmt.Errorf("%s is mode %04o, readable by others than its owner: %w", p, perm, ErrSaltUnread)
	}
	b, err := os.ReadFile(p) //nolint:gosec // skein's own state
	if err != nil {
		return nil, fmt.Errorf("%s: %w: %w", p, ErrSaltUnread, err)
	}
	if len(b) != SaltSize {
		return nil, fmt.Errorf("%s holds %d bytes, not %d: %w", p, len(b), SaltSize, ErrSaltUnread)
	}
	return b, nil
}

// makeSalt writes SaltSize random bytes at p through go-files' write with
// NoReplace: a temp file beside p, flushed and linked to p, which
// fails if p is there already, so the first salt made stays and a second
// maker's is thrown away.
func makeSalt(p string) error {
	if err := mkdirs(filepath.Dir(p), filepath.Dir(p)); err != nil {
		return err
	}
	salt := make([]byte, SaltSize)
	if _, err := rand.Read(salt); err != nil {
		return err
	}
	if err := fwrite.File(p, salt, fwrite.NoReplace(), fwrite.Mode(0o600)); err != nil && !errors.Is(err, fs.ErrExist) {
		return err
	}
	return nil
}
