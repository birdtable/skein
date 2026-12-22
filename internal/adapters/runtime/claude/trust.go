package claude

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/birdtable/go-files/nowait"

	"github.com/birdtable/go-files/confine"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// MaxGlobal is the most read of a home's .claude.json: Claude's own state
// file, which grows with every project it has seen.
const MaxGlobal = 64 << 20

// GlobalFile is where Claude keeps h's global state, trust among it: the
// default home's ~/.claude.json, beside its ~/.claude (EnvHome), or
// CLAUDE_CONFIG_DIR's own.
func GlobalFile(h Home) (string, error) {
	if h.Default {
		if !filepath.IsAbs(h.Dir) {
			return "", errNoUserHome
		}
		return filepath.Join(filepath.Dir(h.Dir), ".claude.json"), nil
	}
	return filepath.Join(h.Dir, ".claude.json"), nil
}

// Trusted is whether Claude has trusted root, a repository's root or a folder
// in no repository, in h: projects["<root>"].hasTrustDialogAccepted, or a
// folder's above it up to root's repository's root (Boundary), read and never
// written. A file that is not there is
// not trusted; one that can't be read is unread, never trusted and never not.
func Trusted(h Home, root string) (spec.Tri, error) { return trustedUpTo(h, root, Boundary(root)) }

// TrustedExact is whether h trusts dir by its own key alone,
// projects["<dir>"].hasTrustDialogAccepted, with no folder above it lending
// trust: what a launcher that checks the exact folder reads. Read and never
// written; unread as Trusted has it.
func TrustedExact(h Home, dir string) (spec.Tri, error) { return trustedUpTo(h, dir, dir) }

func trustedUpTo(h Home, root, upTo string) (spec.Tri, error) {
	path, err := GlobalFile(h)
	if err != nil {
		return spec.Unread, err
	}
	b, err := readNoWait(path, MaxGlobal)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		// no file yet is a home that trusts nothing, as {} is
		return spec.No, nil
	case errors.Is(err, nowait.ErrOverCap):
		return spec.Unread, fmt.Errorf("%s holds more than the %d bytes this reader takes", path, MaxGlobal)
	case err != nil:
		return spec.Unread, err
	}
	return ParseTrusted(b, root, upTo)
}

// Boundary is the folder Claude stops at when it looks above dir for a
// trusted folder: the root of dir's repository, the nearest folder at or
// above dir with a .git of its own, a folder or a file; "" for a folder in no
// repository, which takes trust from any folder above it. Claude 2.1.335
// bounds its walk there, for the folder it starts in and for every added
// directory alike, so a repository's root is trusted by its own key
// alone: a trusted folder above it lends it nothing, and nor does a trusted
// repository around a nested one.
func Boundary(dir string) string {
	for d := dir; ; d = filepath.Dir(d) {
		if fi, err := os.Lstat(filepath.Join(d, ".git")); err == nil && (fi.IsDir() || fi.Mode().IsRegular()) {
			return d
		}
		if d == filepath.Dir(d) {
			return ""
		}
	}
}

// ProjectKey is the key Claude files the folder dir under in a
// .claude.json's projects: the path with each of the system's separators
// written /, so C:/Users/someone/acme where the separator is \ (Claude Code
// 2.1.x's own keys, read off a real file) and the path itself where it is /.
// A key written with the system's own separator is one Claude no longer
// writes, and is read by nobody here.
func ProjectKey(dir string) string { return projectKey(dir, filepath.Separator) }

// projectKey is ProjectKey on a system whose separator is sep.
func projectKey(dir string, sep rune) string {
	if sep == '/' {
		return dir
	}
	return strings.ReplaceAll(dir, string(sep), "/")
}

// ParseTrusted is Trusted over a .claude.json's bytes: root is trusted where
// it, or a folder above it up to and including upTo, is. upTo "" is no bound;
// upTo root is root's own key alone.
func ParseTrusted(b []byte, root, upTo string) (spec.Tri, error) {
	var g struct {
		Projects map[string]struct {
			Trusted *bool `json:"hasTrustDialogAccepted"`
		} `json:"projects"`
	}
	if err := json.Unmarshal(b, &g); err != nil {
		return spec.Unread, errors.New("it is not the JSON Claude writes: " + err.Error())
	}
	for dir := root; ; dir = filepath.Dir(dir) {
		if p, ok := g.Projects[ProjectKey(dir)]; ok && p.Trusted != nil && *p.Trusted {
			return spec.Yes, nil
		}
		if dir == upTo || dir == filepath.Dir(dir) {
			return spec.No, nil
		}
	}
}

// Untrusted is the root of dir's repository where every home was read and
// none trusts it, "" otherwise, or where dir is in no repository: an agent
// started there sits at Claude's trust dialog, which only a person answers.
// It is what status and the view read. git reads the root; with none,
// nothing is untrusted, since a guess here pages a person. A start's own
// write trusts a folder in no repository too (Trust, through
// UntrustedAdded), so status never sees one waiting.
func Untrusted(ctx context.Context, git spec.Git, homes []Home, dir string) string {
	if dir == "" || len(homes) == 0 || git == nil {
		return ""
	}
	root, err := git.Root(ctx, dir)
	if err != nil {
		return ""
	}
	for _, h := range homes {
		if t, err := Trusted(h, root); err != nil || t != spec.No {
			return ""
		}
	}
	return root
}

// UntrustedIn is the folder a start in the home labelled label among homes
// would trust first (Trust: UntrustedAdded, a folder in no repository too),
// "" when no home has that label: what the plan and doctor say.
func UntrustedIn(ctx context.Context, git spec.Git, homes []Home, label, dir string) string {
	for _, h := range homes {
		if h.Label == label {
			return UntrustedAdded(ctx, git, []Home{h}, dir)
		}
	}
	return ""
}

// AddedKey is the folder Claude looks up to decide whether an added
// directory asks: the root of dir's repository where it is in one, else dir
// itself with its links followed (Claude 2.1.335, which reads
// projects["<key>"].hasTrustDialogAccepted, then the folders above it up to
// Boundary). "" for a folder that cannot be named.
func AddedKey(ctx context.Context, git spec.Git, dir string) string {
	if dir == "" || !filepath.IsAbs(dir) {
		return ""
	}
	if git != nil {
		if root, err := git.Root(ctx, dir); err == nil && root != "" {
			return root
		}
	}
	// the links of the part that is there are followed, so a plan names a
	// folder not made yet as the start that makes it will
	if p, err := confine.Resolve(dir); err == nil {
		return p
	}
	return filepath.Clean(dir)
}

// UntrustedAdded is AddedKey of dir where every home was read and none
// trusts it, "" otherwise. Unlike Untrusted it names a folder in no
// repository: a folder skein hands Claude as an added directory is asked
// about whether or not git knows it.
func UntrustedAdded(ctx context.Context, git spec.Git, homes []Home, dir string) string {
	key := AddedKey(ctx, git, dir)
	if key == "" || len(homes) == 0 {
		return ""
	}
	for _, h := range homes {
		if t, err := Trusted(h, key); err != nil || t != spec.No {
			return ""
		}
	}
	return key
}
