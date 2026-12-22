package gitread

// The kept clone facts on disk, so a command, a new process each time,
// starts no git for a clone in which nothing moved. A fact's file holds the
// stats it rests on (kernel/fingerprint) and stands while they do, as in the
// process's memory. None is a record: a file lost, torn or of another
// release is read as not kept, and git is asked.

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	filewrite "github.com/birdtable/go-files/write"

	"github.com/birdtable/skein/internal/kernel/fingerprint"
)

//nolint:gochecknoglobals // the process's one folder of kept facts, named once by the binary, and its count
var (
	disk     atomic.Pointer[diskStore]
	diskHits atomic.Int64
)

// diskStore is where the facts are kept and the release that keeps them.
type diskStore struct{ folder, release string }

// KeepIn has the kept facts of every clone written to folder too, by
// release, and read from it before git is asked. One another release wrote
// is read as not kept, and written over: what a fact holds, or how it is
// read of git, may have changed between the two. A folder or a release of
// "" keeps them in this process alone, as before KeepIn is called.
func KeepIn(folder, release string) { disk.Store(&diskStore{folder, release}) }

// diskFact is a fact's file: what it is about, whole, since the file's name
// is only its digest, the release that wrote it, the fact, and the print it
// rests on.
type diskFact struct {
	About   string          `json:"about"`
	Release string          `json:"release"`
	Fact    json.RawMessage `json:"fact"`
	Print   json.RawMessage `json:"print"`
}

// always keeps every fact read.
func always[V any](V) bool { return true }

// onDisk is read behind the fact of kind and key on disk: that one while
// its print stands, or read's, written there where keep says it may be.
func onDisk[V any](kind, key string, keep func(V) bool, read func(began time.Time) (V, fingerprint.Print, error)) func(time.Time) (V, fingerprint.Print, error) {
	return func(began time.Time) (V, fingerprint.Print, error) {
		about := kind + "\x00" + key
		path, release := diskPath(about)
		if path == "" {
			return read(began)
		}
		if v, p, ok := fromDisk[V](path, about, release); ok {
			diskHits.Add(1)
			return v, p, nil
		}
		v, p, err := read(began)
		if err == nil && keep(v) {
			toDisk(path, diskFact{About: about, Release: release}, v, p)
		}
		return v, p, err
	}
}

// diskPath is the file of what about names and the release that keeps it,
// "" where nothing is kept on disk.
func diskPath(about string) (path, release string) {
	d := disk.Load()
	if d == nil || d.folder == "" || d.release == "" {
		return "", ""
	}
	sum := sha256.Sum256([]byte(about))
	return filepath.Join(d.folder, hex.EncodeToString(sum[:])+".json"), d.release
}

// fromDisk is the fact in the file at path, false where there is none, it
// is about something else or of another release, or a file it rests on moved.
func fromDisk[V any](path, about, release string) (v V, p fingerprint.Print, ok bool) {
	b, err := os.ReadFile(path) //nolint:gosec // skein's own cache file, its name a digest
	if err != nil {
		return v, p, false
	}
	var f diskFact
	if json.Unmarshal(b, &f) != nil || f.About != about || f.Release != release {
		return v, p, false
	}
	if p, err = fingerprint.Saved(os.Stat, f.Print); err != nil {
		return v, p, false
	}
	if _, moved := p.Moved(); moved || json.Unmarshal(f.Fact, &v) != nil {
		var none V
		return none, fingerprint.Print{}, false
	}
	return v, p, true
}

// toDisk writes v to path as the fact f names. One that can't be written is only read
// again by the next process.
func toDisk(path string, f diskFact, v any, p fingerprint.Print) {
	var err error
	if f.Print, err = p.Save(); err != nil {
		return // a file changed as it was read: the next read keeps it
	}
	if f.Fact, err = json.Marshal(v); err != nil {
		return
	}
	b, err := json.Marshal(f)
	if err != nil || os.MkdirAll(filepath.Dir(path), 0o700) != nil {
		return
	}
	_ = filewrite.File(path, b, filewrite.Mode(0o600)) //nolint:errcheck // the fact was read, and is read again where it was not kept
}

// worktreeConfig is the config file of the work tree at dir alone, which
// git reads where the clone turns extensions.worktreeConfig on.
func worktreeConfig(dir string) string {
	gitDir, _ := gitDirs(dir)
	return filepath.Join(gitDir, "config.worktree")
}

// includes is whether a git config of the clone at dir, or one of global,
// includes another file, or can't be read to tell.
func includes(dir string, global []string) bool {
	_, common := gitDirs(dir)
	for _, path := range append([]string{filepath.Join(common, "config"), worktreeConfig(dir)}, global...) {
		b, err := os.ReadFile(path) //nolint:gosec // git's own config files
		if err != nil && !os.IsNotExist(err) || strings.Contains(strings.ToLower(string(b)), "[include") {
			return true
		}
	}
	return false
}
