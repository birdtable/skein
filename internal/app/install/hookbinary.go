// Package install puts what skein runs in its own state folder, where the
// version pins it. It touches no file itself:
// it reads through an fs.FS and writes through a Writer, both of which the
// caller hands in, os.DirFS and a write.File at the edge, and a test hands
// it any tree.
package install

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io/fs"
)

// HookName is the hook binary's name in the state folder's bin, and its
// digest file is the same name with ".sha256" after it.
const HookName = "skein-hook"

// SumName is the digest file's name beside the hook binary.
const SumName = HookName + ".sha256"

// A Writer replaces one file of the state folder's bin whole, making the
// folder when it is not there.
type Writer interface {
	Write(name string, b []byte, perm fs.FileMode) error
}

// Hook copies the hook binary, name in src, to bin's skein-hook through w,
// and writes the sha256 of the copy, read back through bin, beside it as
// hex and a newline. A copy and digest that already match are left as they
// are, and changed says whether anything was written: a second setup with
// the same binary writes nothing. bin is the state folder's bin, as read.
func Hook(src fs.FS, name string, bin fs.FS, w Writer) (changed bool, err error) {
	b, err := fs.ReadFile(src, name)
	if err != nil {
		return false, fmt.Errorf("the hook binary: %w", err)
	}
	if installed(bin, b) {
		return false, nil
	}
	if err := w.Write(HookName, b, 0o700); err != nil {
		return false, fmt.Errorf("%s: %w", HookName, err)
	}
	// The digest is of the copy as it now stands, read back, so it names the
	// binary the version pins and not what src held a moment before.
	copied, err := fs.ReadFile(bin, HookName)
	if err != nil {
		return true, fmt.Errorf("%s, read back: %w", HookName, err)
	}
	if err := w.Write(SumName, digest(copied), 0o600); err != nil {
		return true, fmt.Errorf("%s: %w", SumName, err)
	}
	return true, nil
}

// digest is b's sha256 as the digest file holds it.
func digest(b []byte) []byte {
	sum := sha256.Sum256(b)
	return []byte(hex.EncodeToString(sum[:]) + "\n")
}

// installed is whether bin holds b and its digest.
func installed(bin fs.FS, b []byte) bool {
	have, err := fs.ReadFile(bin, HookName)
	if err != nil || !bytes.Equal(have, b) {
		return false
	}
	got, err := fs.ReadFile(bin, SumName)
	return err == nil && bytes.Equal(got, digest(have))
}
