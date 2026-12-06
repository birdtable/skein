// Package dir is the Template slot's plainest filler: a template
// is a folder on this machine, Root/<name>/<version>, the source the tests and
// a machine without a network use. Fetch copies it into a folder of its own
// under Stage and writes a manifest beside the files: each file's slash path
// and sha256, and the commit it came from, which is "" for a plain folder.
// Verify holds the staged folder to its manifest file by file, so a missing,
// changed or added file is an error naming it, and then to the digest it is
// given. Diff compares two folders' files, the manifest left out.
package dir

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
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

// Manifest is the file Fetch writes at the top of a staged folder.
const Manifest = ".skein-template.json"

// ErrUnknown is a Fetch of a name and version Root holds no folder for.
var ErrUnknown = errors.New("no such template")

// A Template serves the folders under Root, one per name and version, and
// stages each fetch under Stage, a folder the caller owns.
type Template struct {
	Root  string
	Stage string
}

// manifest is what Fetch records of a staged template.
type manifest struct {
	Name    string            `json:"name"`
	Version string            `json:"version"`
	Commit  string            `json:"commit"`
	Files   map[string]string `json:"files"`
}

// Fetch copies Root/name/version into a folder of its own under Stage, with
// its manifest. A name or version that is not one path element is refused,
// and so is a source holding anything but folders and regular files.
func (t *Template) Fetch(name, version string) (spec.Folder, error) {
	for _, e := range []string{name, version} {
		if e == "" || e == "." || e == ".." || strings.ContainsAny(e, `/\`) {
			return spec.Folder{}, fmt.Errorf("template %q at %q: a name and a version are each one folder name", name, version)
		}
	}
	src := filepath.Join(t.Root, name, version)
	if fi, err := os.Stat(src); err != nil || !fi.IsDir() {
		return spec.Folder{}, fmt.Errorf("%w: %s@%s, no folder at %s", ErrUnknown, name, version, src)
	}
	dst, err := os.MkdirTemp(t.Stage, "template-")
	if err != nil {
		return spec.Folder{}, err
	}
	if err := copyTree(src, dst); err != nil {
		return spec.Folder{}, fmt.Errorf("template %s@%s: %w", name, version, err)
	}
	sums, err := files(dst)
	if err != nil {
		return spec.Folder{}, err
	}
	b, err := json.MarshalIndent(manifest{Name: name, Version: version, Files: sums}, "", "  ")
	if err != nil {
		return spec.Folder{}, err
	}
	if err := write.File(filepath.Join(dst, Manifest), append(b, '\n'), write.Mode(0o600)); err != nil {
		return spec.Folder{}, err
	}
	return spec.Folder{Path: dst, Digest: digest(sums)}, nil
}

// Verify holds f to its manifest, naming the first file missing, changed or
// not in it, then the manifest's digest to want.
func (t *Template) Verify(f spec.Folder, want string) error {
	b, err := os.ReadFile(filepath.Join(f.Path, Manifest))
	if err != nil {
		return fmt.Errorf("template at %s: its manifest could not be read: %w", f.Path, err)
	}
	var m manifest
	if err := json.Unmarshal(b, &m); err != nil {
		return fmt.Errorf("template at %s: its manifest could not be read: %w", f.Path, err)
	}
	if m.Commit != f.Commit {
		return fmt.Errorf("template at %s: commit %q, its manifest says %q", f.Path, f.Commit, m.Commit)
	}
	have, err := files(f.Path)
	if err != nil {
		return err
	}
	for _, p := range sorted(m.Files) {
		switch h, ok := have[p]; {
		case !ok:
			return fmt.Errorf("template at %s: %s is missing", f.Path, p)
		case h != m.Files[p]:
			return fmt.Errorf("template at %s: %s changed since the fetch", f.Path, p)
		}
	}
	for _, p := range sorted(have) {
		if _, ok := m.Files[p]; !ok {
			return fmt.Errorf("template at %s: %s is not in its manifest", f.Path, p)
		}
	}
	if got := digest(m.Files); got != want {
		return fmt.Errorf("template at %s: digest %s, want %s", f.Path, got, want)
	}
	return nil
}

// Diff lists each file where copied differs from current, by path: one in
// both with other bytes, one only current has (Have ""), and one only copied
// has (Want "").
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

// digest is the sha256 over each file's slash path and the digest of its
// bytes, in path order, the fake's digest too.
func digest(sums map[string]string) string {
	h := sha256.New()
	for _, p := range sorted(sums) {
		_, _ = h.Write([]byte(p + "\x00" + sums[p] + "\n"))
	}
	return hex.EncodeToString(h.Sum(nil))
}

// files is each regular file under dir by its slash path, with the sha256 of
// its bytes, the manifest left out.
func files(dir string) (map[string]string, error) {
	out := map[string]string{}
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || !d.Type().IsRegular() {
			return err
		}
		rel, err := filepath.Rel(dir, p)
		if err != nil {
			return err
		}
		if rel == Manifest {
			return nil
		}
		b, err := os.ReadFile(p) //nolint:gosec // G304: a folder Fetch staged, or the caller's copy of it
		if err != nil {
			return err
		}
		sum := sha256.Sum256(b)
		out[filepath.ToSlash(rel)] = hex.EncodeToString(sum[:])
		return nil
	})
	return out, err
}

// copyTree copies src's folders and regular files into dst; a link or any
// other kind of file is refused, naming it, so a template reaches nothing
// outside its folder.
func copyTree(src, dst string) error {
	return filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, p)
		if err != nil {
			return err
		}
		to := filepath.Join(dst, rel)
		switch {
		case d.IsDir():
			return os.MkdirAll(to, 0o700)
		case !d.Type().IsRegular():
			return fmt.Errorf("%s is not a regular file", filepath.ToSlash(rel))
		case rel == Manifest:
			return fmt.Errorf("%s is the manifest's own name", Manifest)
		}
		b, err := os.ReadFile(p) //nolint:gosec // G304: a file of the template folder Root holds
		if err != nil {
			return err
		}
		return write.File(to, b, write.Mode(0o600))
	})
}

// sorted is m's keys in order.
func sorted(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}
