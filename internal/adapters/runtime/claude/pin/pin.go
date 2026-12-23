// Package pin is the hook binary as a launch names it: the
// fixed path setup installs it at in skein's state folder, never a name the
// PATH resolves, and the digest setup wrote beside it, which the session's
// environment carries so the version joins on the binary that ran. It reads
// the digest through an fs.FS the caller hands in and runs nothing.
package pin

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"regexp"
)

// Name is the hook binary's name in the state folder's bin, as setup
// installs it, and SumName its digest file beside it. app/install writes
// both; an adapter can't import it, so the names are written here too.
const (
	Name    = "skein-hook"
	SumName = Name + ".sha256"
)

// EnvDigest is the variable a session's environment carries the hook
// binary's digest in.
const EnvDigest = "SKEIN_HOOK_DIGEST"

// sha256Hex is a digest as the digest file holds it, without its newline.
var sha256Hex = regexp.MustCompile(`^[0-9a-f]{64}$`)

// Command is the hook binary's path for a hook entry: Name in bin, the
// state folder's bin, which must be absolute, since a hook entry run by a
// bare name runs whatever the PATH finds first.
func Command(bin string) (string, error) {
	if !filepath.IsAbs(bin) {
		return "", fmt.Errorf("the hook binary is named by a fixed path, and %q is not absolute", bin)
	}
	return filepath.Join(filepath.Clean(bin), Name), nil
}

// Digest is the hook binary's sha256 as setup wrote it in bin, read
// through fsys, the state folder's bin. A digest file that is missing,
// unread or not one sha256 in hex is an error and never "", so a launch
// never carries a digest no binary has.
func Digest(bin fs.FS) (string, error) {
	b, err := fs.ReadFile(bin, SumName)
	if err != nil {
		return "", fmt.Errorf("the hook binary's digest: %w", err)
	}
	d := string(bytes.TrimSuffix(b, []byte("\n")))
	if !sha256Hex.MatchString(d) {
		return "", errors.New("the hook binary's digest file holds no sha256: run skein fleet init again")
	}
	return d, nil
}

// Env is the session's environment entry for digest.
func Env(digest string) (key, value string) { return EnvDigest, digest }
