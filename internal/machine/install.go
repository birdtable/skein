package machine

// The skein installed on this machine, as files: whether a path runs, the
// skein on PATH (os/exec's lookup, which runs nothing), what a plugin's hooks file holds, and when a
// binary last changed.

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// Runnable is whether p is a file this user may run, as exec.LookPath judges
// a path: access(2)'s X_OK for this user, the mode bits only where the
// system can't say. A name with no separator is looked up on PATH:
// callers hand it a path.
func Runnable(p string) bool {
	if !strings.ContainsRune(p, os.PathSeparator) {
		p = "." + string(os.PathSeparator) + p
	}
	_, err := exec.LookPath(p)
	return err == nil
}

// Program is the full path of the program a command line's first word
// names, by exec.LookPath, or its error: a file only the current folder
// holds is exec.ErrDot, as a command run by that name gets.
func Program(name string) (string, error) {
	p, err := exec.LookPath(name)
	if err != nil {
		return "", err
	}
	return filepath.Abs(p)
}

// OnPATH is the first file called name on PATH that this user may run, or
// "", by exec.LookPath: PATHEXT on Windows, and an empty or relative entry
// that finds it first reads as not on PATH (exec.ErrDot), never a later one.
// A lookup runs nothing; R8's table names it (oneinterface_test.go).
func OnPATH(name string) string {
	p, err := exec.LookPath(name)
	if err != nil { // exec.ErrDot and exec.ErrNotFound both read as not on PATH
		return ""
	}
	return p
}

// ReadHooks is the hooks file at path, as written: skein's own plugin's.
func ReadHooks(path string) ([]byte, error) {
	return os.ReadFile(path) //nolint:gosec // skein's own plugin
}

// Modified is when the file at p last changed, false when it can't be read.
func Modified(p string) (time.Time, bool) {
	st, err := os.Stat(p)
	if err != nil {
		return time.Time{}, false
	}
	return st.ModTime(), true
}
