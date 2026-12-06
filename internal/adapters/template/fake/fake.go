// Package fake is the Template slot's fake: it serves templates
// from fixtures it holds in memory, so the app and the surfaces test a
// template's fetch, check and drift without a network or a repo. Fetch
// stages a fixture's files under the folder it is given; a fetched folder's
// digest covers each file's path and bytes, so a changed, added or removed
// file changes it.
package fake

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/birdtable/go-files/write"

	"github.com/birdtable/skein/internal/kernel/spec"
)

var _ spec.Template = (*Template)(nil)

// ErrUnknown is a Fetch of a name and version the fake holds no fixture for.
var ErrUnknown = errors.New("no such template")

// A Template serves Fixtures, keyed "name@version", each a template's files
// by their slash path. Fetch stages them under Stage, a folder the caller
// owns, and Commit is the commit every fetch says it came from.
type Template struct {
	Stage    string
	Commit   string
	Fixtures map[string]map[string]string
}

// Fetch stages the fixture name@version in a folder of its own under Stage.
func (t *Template) Fetch(name, version string) (spec.Folder, error) {
	files, ok := t.Fixtures[name+"@"+version]
	if !ok {
		return spec.Folder{}, fmt.Errorf("%w: %s@%s", ErrUnknown, name, version)
	}
	dir, err := os.MkdirTemp(t.Stage, "template-")
	if err != nil {
		return spec.Folder{}, err
	}
	for p, body := range files {
		dst := filepath.Join(dir, filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
			return spec.Folder{}, err
		}
		if err := write.File(dst, []byte(body), write.Mode(0o600)); err != nil {
			return spec.Folder{}, err
		}
	}
	sum, err := Digest(dir)
	if err != nil {
		return spec.Folder{}, err
	}
	return spec.Folder{Path: dir, Digest: sum, Commit: t.Commit}, nil
}

// Verify checks f's files against digest: a mismatch is an error naming both.
func (t *Template) Verify(f spec.Folder, digest string) error {
	got, err := Digest(f.Path)
	if err != nil {
		return err
	}
	if got != digest {
		return fmt.Errorf("template at %s: digest %s, want %s", f.Path, got, digest)
	}
	return nil
}

// Diff lists each file where copied differs from current, by path: one in
// both with other bytes, one only current has (Have ""), and one only
// copied has (Want "").
func (t *Template) Diff(copied, current spec.Folder) ([]spec.Drift, error) {
	have, err := files(copied.Path)
	if err != nil {
		return nil, err
	}
	want, err := files(current.Path)
	if err != nil {
		return nil, err
	}
	var out []spec.Drift
	for p, w := range want {
		if h := have[p]; h != w {
			out = append(out, spec.Drift{Path: p, Want: w, Have: h})
		}
	}
	for p, h := range have {
		if _, ok := want[p]; !ok {
			out = append(out, spec.Drift{Path: p, Have: h})
		}
	}
	slices.SortFunc(out, func(a, b spec.Drift) int { return strings.Compare(a.Path, b.Path) })
	return out, nil
}

// Digest is dir's digest: the sha256 over each regular file's slash path
// and the digest of its bytes, in path order.
func Digest(dir string) (string, error) {
	fs, err := files(dir)
	if err != nil {
		return "", err
	}
	paths := make([]string, 0, len(fs))
	for p := range fs {
		paths = append(paths, p)
	}
	slices.Sort(paths)
	h := sha256.New()
	for _, p := range paths {
		_, _ = h.Write([]byte(p + "\x00" + fs[p] + "\n"))
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// files is each regular file under dir by its slash path, with the sha256
// of its bytes.
func files(dir string) (map[string]string, error) {
	out := map[string]string{}
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || !d.Type().IsRegular() {
			return err
		}
		b, err := os.ReadFile(p) //nolint:gosec // G304: a folder this fake staged, or the caller's copy of it
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(dir, p)
		if err != nil {
			return err
		}
		sum := sha256.Sum256(b)
		out[filepath.ToSlash(rel)] = hex.EncodeToString(sum[:])
		return nil
	})
	return out, err
}
