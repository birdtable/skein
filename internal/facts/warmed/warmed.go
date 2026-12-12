// Package warmed is the store of what a repo's setup step made: the hash
// of a worktree's inputs, each worktree's record of what its outputs were
// made from (in the agent's folder in skein's state), and the warm install
// kept once per hash (under skein's state), each read and written here.
// What to do with them is internal/app/warm's.
package warmed

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/birdtable/go-files/write"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// Hash is a step's key: sha256 over each input, in the order the roster
// lists them, as its path, its size and its bytes, read inside root. A
// missing or unreadable input is an error naming it.
func Hash(root string, inputs []string) (string, error) {
	r, err := os.OpenRoot(root)
	if err != nil {
		return "", err
	}
	defer func() { _ = r.Close() }() //nolint:errcheck // a read-only root's close loses nothing
	h := sha256.New()
	for _, in := range inputs {
		if err := hashOne(r, in, h); err != nil {
			return "", fmt.Errorf("input %s: %w", in, err)
		}
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// hashOne writes one input's path, size and bytes into h.
func hashOne(r *os.Root, in string, h io.Writer) error {
	f, err := r.Open(in)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }() //nolint:errcheck // a read's close loses nothing
	info, err := f.Stat()
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return errors.New("not a file")
	}
	_, _ = io.WriteString(h, in+"\x00"+strconv.FormatInt(info.Size(), 10)+"\x00") //nolint:errcheck // a hash's Write never fails
	_, err = io.Copy(h, f)
	return err
}

// A Record is what a worktree's outputs were last made from: the inputs'
// hash, when, and each output's modification time once made. An install
// by hand moves an output's time, and the record no longer holds.
type Record struct {
	Hash    string               `json:"hash"`
	Made    time.Time            `json:"made"`
	Outputs map[string]time.Time `json:"outputs"`
}

// RecordFile is where agent's record of repo's step is kept, in its
// folder in skein's state (paths.Dirs.Agent).
func RecordFile(agentDir, repo string) string {
	return filepath.Join(agentDir, "setup", strings.ReplaceAll(repo, "/", "--")+".json")
}

// Read is the record at path, and false where there is none.
func Read(path string) (Record, bool, error) {
	b, err := os.ReadFile(path) //nolint:gosec // the path is skein's own, under its state folder
	if errors.Is(err, os.ErrNotExist) {
		return Record{}, false, nil
	}
	if err != nil {
		return Record{}, false, err
	}
	var rec Record
	if err := json.Unmarshal(b, &rec); err != nil {
		return Record{}, false, fmt.Errorf("%s: %w", path, err)
	}
	return rec, true, nil
}

// Holds is whether rec says root's outputs were made from hash and none
// was made again since.
func Holds(rec Record, root, hash string, outputs []string) bool {
	if rec.Hash != hash {
		return false
	}
	for _, out := range outputs {
		info, err := os.Stat(filepath.Join(root, out))
		if err != nil || !info.ModTime().Equal(rec.Outputs[out]) {
			return false
		}
	}
	return true
}

// Write records that root's outputs were made from hash at made, with
// each output's time now. An output not there is an error naming it.
func Write(path, hash string, made time.Time, root string, outputs []string) error {
	rec := Record{Hash: hash, Made: made.UTC(), Outputs: map[string]time.Time{}}
	for _, out := range outputs {
		info, err := os.Stat(filepath.Join(root, out))
		if err != nil {
			return fmt.Errorf("no %s was made: %w", out, err)
		}
		rec.Outputs[out] = info.ModTime()
	}
	b, err := json.Marshal(rec)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return err
	}
	return write.File(path, b, write.Mode(0o600))
}

// Template is where the warm install for repo at hash is kept, under
// skein's state folder: its outputs, and the file done once whole.
func Template(state, repo, hash string) string {
	return filepath.Join(state, "setup", strings.ReplaceAll(repo, "/", "--"), hash)
}

// done is the file a template holds once every output is in it.
const done = "done"

// Whole is whether the template at dir holds every output.
func Whole(dir string) bool {
	_, err := os.Stat(filepath.Join(dir, done))
	return err == nil
}

// CloneIn puts each output's clone from template in place of root's: what
// is there is removed first. spec.ErrNoClone leaves the output absent, for
// the step to make.
func CloneIn(ctx context.Context, c spec.Cloner, template, root string, outputs []string) error {
	for _, out := range outputs {
		dst := filepath.Join(root, out)
		if err := os.RemoveAll(dst); err != nil {
			return err
		}
		if err := c.Clone(ctx, filepath.Join(template, out), dst); err != nil {
			return err
		}
	}
	return nil
}

// Keep makes root's outputs the warm install at template: each cloned into
// a folder of its own beside it, marked whole, then put in its place, the
// one there before removed. A folder half made is removed.
func Keep(ctx context.Context, c spec.Cloner, root, template, hash string, outputs []string) error {
	part := fmt.Sprintf("%s.part-%d", template, os.Getpid())
	err := keepIn(ctx, c, root, part, hash, outputs)
	if err == nil {
		if err = os.RemoveAll(template); err == nil {
			err = os.Rename(part, template) //nolint:forbidigo // a whole folder moves into place: go-files/write replaces a file, not a folder
		}
	}
	return errors.Join(err, os.RemoveAll(part))
}

// keepIn clones each output into part and marks it whole.
func keepIn(ctx context.Context, c spec.Cloner, root, part, hash string, outputs []string) error {
	if err := os.RemoveAll(part); err != nil {
		return err
	}
	for _, out := range outputs {
		to := filepath.Join(part, out)
		if err := os.MkdirAll(filepath.Dir(to), 0o750); err != nil {
			return err
		}
		if err := c.Clone(ctx, filepath.Join(root, out), to); err != nil {
			return err
		}
	}
	return write.File(filepath.Join(part, done), []byte(hash+"\n"), write.Mode(0o600))
}

// Top is the checkout holding dir: the nearest folder up from it with a
// .git, a folder in a clone and a file in a worktree.
func Top(dir string) (string, bool) {
	for d := filepath.Clean(dir); ; {
		if _, err := os.Lstat(filepath.Join(d, ".git")); err == nil {
			return d, true
		}
		up := filepath.Dir(d)
		if up == d {
			return "", false
		}
		d = up
	}
}

// Seen is whether agentDir holds a record of any repo's step: one stat, so
// a hook can ask it of every shell call.
func Seen(agentDir string) bool {
	_, err := os.Stat(filepath.Join(agentDir, "setup"))
	return err == nil
}

// Drop removes repo's warm installs under state that no worktree's record
// on this machine names (every project's agents' records, under state)
// and that were kept before cutoff, and is how many it removed. A record
// that can't be read keeps every install: nothing is dropped on a guess.
func Drop(state, repo string, cutoff time.Time) (int, error) {
	name := strings.ReplaceAll(repo, "/", "--")
	records, err := filepath.Glob(filepath.Join(state, "*", "agents", "*", "setup", name+".json"))
	if err != nil {
		return 0, err
	}
	held := map[string]bool{}
	for _, r := range records {
		rec, ok, err := Read(r)
		if err != nil {
			return 0, err
		}
		if ok {
			held[rec.Hash] = true
		}
	}
	kept, err := filepath.Glob(filepath.Join(state, "setup", name, "*", done))
	if err != nil {
		return 0, err
	}
	n := 0
	for _, d := range kept {
		info, err := os.Stat(d)
		dir := filepath.Dir(d)
		if err != nil || held[filepath.Base(dir)] || !info.ModTime().Before(cutoff) {
			continue
		}
		if err := os.RemoveAll(dir); err != nil {
			return n, err
		}
		n++
	}
	return n, nil
}
