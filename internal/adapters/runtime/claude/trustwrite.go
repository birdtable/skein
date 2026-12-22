package claude

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/birdtable/go-files/confine"
	"github.com/birdtable/go-files/nowait"
	"github.com/birdtable/go-files/write"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/step"
)

// TrustAttempts is how many times Trust reads, changes and replaces the file
// before it refuses: each attempt a live session wrote the file under it.
const TrustAttempts = 3

// Trust marks root, a repository's root, trusted in h: it sets
// projects["<root>"].hasTrustDialogAccepted to true in h's .claude.json and
// changes nothing else in it. Claude 2.1.312 reads that key and no other for
// the folder-trust dialog; it has no flag or setting for it.
//
// The file is Claude's own and live sessions rewrite it, so the change is a
// whole new file renamed over the old one, and only if the old one still
// holds the bytes Trust read, or is still absent. A file that moved is read
// again; after TrustAttempts moves it
// is refused by name, since a write that can't be made says so. A file that is
// not JSON, or is too large, is left as it is.
func Trust(h Home, root string) error {
	return replaceGlobal(h, "trusted "+root, func(b []byte) ([]byte, bool, error) { return withTrust(b, root) })
}

// An edit is one change to a .claude.json's bytes: the new bytes, and whether
// anything changed. Every key it does not name stays as written.
type edit func(b []byte) (out []byte, changed bool, err error)

// replaceGlobal makes e's change to h's .claude.json by the whole-file
// replacement Trust describes, under Claude's own lock on the file (lockGlobal),
// and refuses by name, saying what it was doing, after TrustAttempts moves of
// the file.
func replaceGlobal(h Home, what string, e edit) error {
	path, err := GlobalFile(h)
	if err != nil {
		return err
	}
	unlock, err := lockGlobal(path, what)
	if err != nil {
		return err
	}
	defer unlock()
	path, err = resolveGlobal(path)
	if err != nil {
		return err
	}
	for range TrustAttempts {
		done, err := replaceOnce(path, e)
		if err != nil || done {
			return err
		}
	}
	return fmt.Errorf("%s changed under skein %d times while it %s: a live session is writing it; nothing was changed, try again", path, TrustAttempts, what)
}

// afterRead runs between replaceOnce's read of the file and its write: a
// test writes the file here to lose the race. The window from go-files'
// own look to its rename is go-files' to test.
var afterRead = func() {} //nolint:gochecknoglobals // test seam: a test writes between the read and the write

// replaceOnce is one attempt: done is false when the file moved under it.
// The write is go-files write.File, and only over the bytes replaceOnce read:
// IfHolds looks at the name again and hashes it again just before the
// rename, and NoReplace makes a file that was absent only while it still is.
// The file keeps its mode, or is 0600 when it is made.
func replaceOnce(path string, e edit) (done bool, err error) {
	b, err := readCapped(path)
	absent := errors.Is(err, fs.ErrNotExist)
	if err != nil && !absent {
		return false, err
	}
	out, changed, err := e(b)
	if err != nil {
		return false, fmt.Errorf("%s %w", path, err)
	}
	if !changed {
		return true, nil
	}
	afterRead()
	opts := []write.Option{write.KeepMode(), write.NoReplace()}
	if !absent {
		opts = []write.Option{write.KeepMode(), write.IfHolds(sha256.Sum256(b))}
	}
	err = write.File(path, out, opts...)
	if absent && errors.Is(err, fs.ErrExist) {
		if fi, lerr := os.Lstat(path); lerr == nil && fi.Mode()&fs.ModeSymlink != 0 {
			return false, fmt.Errorf("%s is a link to nothing: skein writes no file through it, and nothing was changed", path)
		}
	}
	if errors.Is(err, write.ErrChanged) || errors.Is(err, fs.ErrExist) || (!absent && errors.Is(err, fs.ErrNotExist)) {
		return false, nil
	}
	return err == nil, err
}

// readCapped is the .claude.json at path, read as readNoWait reads it.
func readCapped(path string) ([]byte, error) {
	b, err := readNoWait(path, MaxGlobal)
	if errors.Is(err, nowait.ErrOverCap) {
		return nil, fmt.Errorf("%s holds more than the %d bytes this writer takes", path, MaxGlobal)
	}
	return b, err
}

// resolveGlobal is path with every link on it followed, where the write goes:
// a path that can't be resolved is an error, never written as
// spelled. A link to nothing is left as the link itself, which replaceOnce
// refuses by name, so no file is made where it leads.
func resolveGlobal(path string) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	p, err := confine.Resolve(abs)
	if err != nil {
		return "", fmt.Errorf("%s: its links could not be followed, so nothing was changed: %w", path, err)
	}
	if _, err := os.Lstat(p); errors.Is(err, fs.ErrNotExist) {
		return abs, nil
	}
	return p, nil
}

// globalObject is b, a .claude.json (nil is none yet), as the object it must
// be to be written to, or the reason it is left as it is. withTrust,
// withAccepted and WriteRefusal all read it, so a plan and its apply cannot
// disagree about a file that holds null.
func globalObject(b []byte) (map[string]json.RawMessage, error) {
	top := map[string]json.RawMessage{}
	if len(bytes.TrimSpace(b)) > 0 {
		if err := json.Unmarshal(b, &top); err != nil {
			return nil, errors.New("is not the JSON Claude writes, so it is left as it is: " + err.Error())
		}
		if top == nil { // a literal null decodes to a nil map
			return nil, errors.New("holds null, not the JSON object Claude writes, so it is left as it is")
		}
	}
	return top, nil
}

// WriteRefusal is, where h's .claude.json is one Trust and Accept would
// refuse to write, the words of that refusal, path first as the apply's error
// has it; "" where it is absent, unreadable (the reads say so) or an object.
func WriteRefusal(h Home) string {
	path, err := GlobalFile(h)
	if err != nil {
		return ""
	}
	path, err = resolveGlobal(path)
	if err != nil {
		return "" // the reads say why it is unread
	}
	b, err := readCapped(path)
	if err != nil {
		return ""
	}
	if _, err := globalObject(b); err != nil {
		return path + " " + err.Error()
	}
	return ""
}

// WriteRefusal is WriteRefusal for the home labelled label, "" when no home
// has that label. It is runtime.TrustRefuser.
func (c *Claude) WriteRefusal(label string) string {
	for _, h := range c.Homes {
		if h.Label == label {
			return WriteRefusal(h)
		}
	}
	return ""
}

// TrustWrite names Trust's write of root in the home labelled label, for the
// plan: the key, and ~/.claude.json for the default home or the
// home's .claude.json by its label, never its folder. It is
// runtime.TrustNamer.
func (c *Claude) TrustWrite(label, root string) string {
	for _, h := range c.Homes {
		if h.Label != label {
			continue
		}
		file := "~/.claude.json"
		if !h.Default {
			file = "the .claude.json of home " + label
		}
		return fmt.Sprintf("projects[%q].hasTrustDialogAccepted in %s", ProjectKey(root), file)
	}
	return ""
}

// AddedTrustWrite is the key TrustAdded would trust for dir in the home
// labelled label and TrustWrite's name for it, both "" where it would write
// nothing. It is runtime.AddedTruster's.
func (c *Claude) AddedTrustWrite(ctx context.Context, label, dir string) (key, line string) {
	for _, h := range c.Homes {
		if h.Label == label {
			if key = UntrustedAdded(ctx, c.Git, []Home{h}, dir); key != "" {
				line = c.TrustWrite(label, key)
			}
			break
		}
	}
	return key, line
}

// withTrust is b, a .claude.json (nil is none yet), with root trusted, and
// whether that changed it. Every other key is kept as written.
func withTrust(b []byte, root string) (out []byte, changed bool, err error) {
	top, err := globalObject(b)
	if err != nil {
		return nil, false, err
	}
	if t, _ := ParseTrusted(b, root, root); t == spec.Yes && len(b) > 0 {
		return b, false, nil
	}
	projects := map[string]json.RawMessage{}
	if raw, ok := top["projects"]; ok {
		if err := json.Unmarshal(raw, &projects); err != nil || projects == nil {
			return nil, false, errors.New("has a projects entry that is not an object, so it is left as it is")
		}
	}
	root = ProjectKey(root)
	project := map[string]json.RawMessage{}
	if raw, ok := projects[root]; ok {
		if err := json.Unmarshal(raw, &project); err != nil || project == nil {
			return nil, false, errors.New("has a projects entry for " + root + " that is not an object, so it is left as it is")
		}
	}
	project["hasTrustDialogAccepted"] = json.RawMessage("true")
	if projects[root], err = json.Marshal(project); err != nil {
		return nil, false, err
	}
	if top["projects"], err = json.Marshal(projects); err != nil {
		return nil, false, err
	}
	out, err = json.MarshalIndent(top, "", "  ")
	return append(out, '\n'), true, err
}

// ErrNoGit is a Trust with no Git to read the repository's root: it trusts
// nothing.
var ErrNoGit = errors.New("no git to read the repository's root, so nothing is trusted")

// Trust is Trust for the folder dir in the home labelled label: the root of
// dir's repository, or dir itself where it is in none (UntrustedAdded), when
// every home read and none trusts it. It says which folder it trusted, ""
// when there was nothing to do. It is runtime.Truster,
// and an act of ctx's step (step.Act).
func (c *Claude) Trust(ctx context.Context, label, dir string) (root string, err error) {
	return wrote(ctx, func(ctx context.Context) (string, error) { return c.trustRoot(ctx, label, dir) })
}

func (c *Claude) trustRoot(ctx context.Context, label, dir string) (string, error) {
	if c.Git == nil {
		return "", ErrNoGit
	}
	for _, h := range c.Homes {
		if h.Label != label {
			continue
		}
		root := UntrustedAdded(ctx, c.Git, []Home{h}, dir)
		if root == "" {
			return "", nil
		}
		return root, Trust(h, root)
	}
	return "", nil
}

// TrustAdded is Trust for a folder skein hands Claude as an added directory,
// in the home labelled label: the key Claude looks up for dir (AddedKey),
// when every home read and none trusts it. It says which key it trusted, ""
// when there was nothing to do. It is runtime.AddedTruster, and an act of ctx's step.
func (c *Claude) TrustAdded(ctx context.Context, label, dir string) (root string, err error) {
	return wrote(ctx, func(ctx context.Context) (string, error) { return c.trustAdded(ctx, label, dir) })
}

func (c *Claude) trustAdded(ctx context.Context, label, dir string) (string, error) {
	for _, h := range c.Homes {
		if h.Label != label {
			continue
		}
		key := UntrustedAdded(ctx, c.Git, []Home{h}, dir)
		if key == "" {
			return "", nil
		}
		return key, Trust(h, key)
	}
	return "", nil
}

// wrote is do, a write in Claude's own file, as an act of ctx's step: refused
// once the step was left. Its answer is do's.
func wrote(ctx context.Context, do func(context.Context) (string, error)) (said string, err error) {
	err = step.Act(ctx, func(ctx context.Context) error {
		said, err = do(ctx)
		return err
	})
	return said, err
}
