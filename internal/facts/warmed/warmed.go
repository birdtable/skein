// Package warmed is the store of what a repo's setup step made: the hash
// of a worktree's inputs and each worktree's record of what its outputs
// were made from (in the agent's folder in skein's state), each read and
// written here, and the excluded paths set aside while the step runs.
// What to do with them is internal/app/warm's.
package warmed

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime/debug"
	"strconv"
	"strings"
	"time"

	"github.com/birdtable/go-files/write"
)

// Hash is a step's key: sha256 over the system and processor skein was
// built for (an install can hold native code, made for one of each), then
// each input, in the order the roster lists them, as its path, its size and
// its bytes, read inside root. A missing or unreadable input is an error
// naming it.
func Hash(root string, inputs []string) (string, error) { return hashOn(Platform(), root, inputs) }

// hashOn is Hash for a binary built for platform.
func hashOn(platform, root string, inputs []string) (string, error) {
	r, err := os.OpenRoot(root)
	if err != nil {
		return "", err
	}
	defer func() { _ = r.Close() }() //nolint:errcheck // a read-only root's close loses nothing
	h := sha256.New()
	_, _ = io.WriteString(h, "platform\x00"+platform+"\x00") //nolint:errcheck // a hash's Write never fails
	for _, in := range inputs {
		if err := hashOne(r, in, h); err != nil {
			return "", fmt.Errorf("input %s: %w", in, err)
		}
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// Platform is the system and processor this binary was built for, as its
// build record names them ("darwin/arm64"): a Mac's install and a Linux
// box's of the same inputs are two installs. It reads no system itself, so
// it is no system's code; a binary with no build record is "unknown".
func Platform() string {
	bi, ok := debug.ReadBuildInfo()
	if !ok {
		return "unknown"
	}
	var goos, arch string
	for _, s := range bi.Settings {
		switch s.Key {
		case "GOOS":
			goos = s.Value
		case "GOARCH":
			arch = s.Value
		}
	}
	if goos == "" || arch == "" {
		return "unknown"
	}
	return goos + "/" + arch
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

// SetAside moves each path of exclude that root holds into a folder beside
// root, so a step that makes its outputs again (an install that empties
// node_modules) never removes or overwrites one; the restore it returns
// removes whatever the step made at those paths and moves each back. One
// that can't be set aside is an error, with the ones before it moved back,
// and the step should not run.
func SetAside(root string, exclude []string) (restore func() error, err error) {
	aside := filepath.Join(filepath.Dir(root), fmt.Sprintf(".%s.warm-aside-%d", filepath.Base(root), os.Getpid()))
	var held []string
	back := func(made bool) error {
		var errs []error
		for _, x := range exclude {
			if made {
				errs = append(errs, os.RemoveAll(filepath.Join(root, x)))
			}
		}
		for _, x := range held {
			to := filepath.Join(root, x)
			errs = append(errs, os.MkdirAll(filepath.Dir(to), 0o750))
			errs = append(errs, os.Rename(filepath.Join(aside, x), to)) //nolint:forbidigo // a folder moves back whole: go-files/write replaces a file, not a folder
		}
		return errors.Join(append(errs, os.RemoveAll(aside))...)
	}
	for _, x := range exclude {
		from := filepath.Join(root, x)
		if _, err := os.Lstat(from); errors.Is(err, os.ErrNotExist) {
			continue
		}
		to := filepath.Join(aside, x)
		err := os.MkdirAll(filepath.Dir(to), 0o750)
		if err == nil {
			err = os.Rename(from, to) //nolint:forbidigo // a folder moves aside whole: go-files/write replaces a file, not a folder
		}
		if err != nil {
			return nil, errors.Join(fmt.Errorf("%s can't be set aside: %w", x, err), back(false))
		}
		held = append(held, x)
	}
	return func() error { return back(true) }, nil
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
