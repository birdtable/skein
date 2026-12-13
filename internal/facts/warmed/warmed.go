// Package warmed is the store of a repo's setup step's runs: the hash of a
// worktree's inputs and each worktree's record of its last run (in the
// agent's folder in skein's state), each read and written here. It keeps
// nothing the step made.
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

// A Record is a worktree's last run of its repo's setup step: the inputs'
// hash it ran for, when it ended, its exit code, the worktree it ran in and
// the job it took, and the run's id: the job and when it ended, as the
// ledger's job taken line has them.
type Record struct {
	Hash string    `json:"hash"`
	Ran  time.Time `json:"ran"`
	Code int       `json:"code"`
	Dir  string    `json:"dir,omitempty"`
	Job  string    `json:"job,omitempty"`
}

// ID is the run's id, job@end (build@2026-12-12T22:00:00Z).
func (r Record) ID() string { return r.Job + "@" + r.Ran.UTC().Format(time.RFC3339) }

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

// running is the mark beside a worktree's record, at record, of a run
// under way: when it began.
func running(record string) string { return strings.TrimSuffix(record, ".json") + ".running" }

// MarkRunning marks a run under way since at, beside the record at record.
func MarkRunning(record string, at time.Time) error {
	if err := os.MkdirAll(filepath.Dir(record), 0o750); err != nil {
		return err
	}
	return write.File(running(record), []byte(at.UTC().Format(time.RFC3339)+"\n"), write.Mode(0o600))
}

// Running is when the run under way beside record began, and false where
// none is marked or the mark can't be read.
func Running(record string) (time.Time, bool) {
	b, err := os.ReadFile(running(record))
	if err != nil {
		return time.Time{}, false
	}
	at, err := time.Parse(time.RFC3339, strings.TrimSpace(string(b)))
	return at, err == nil
}

// DoneRunning removes the mark of a run under way beside record.
func DoneRunning(record string) error {
	if err := os.Remove(running(record)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// Write records rec at path.
func Write(path string, rec Record) error {
	rec.Ran = rec.Ran.UTC()
	b, err := json.Marshal(rec)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return err
	}
	return write.File(path, b, write.Mode(0o600))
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
