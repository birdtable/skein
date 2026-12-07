package main

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"time"
)

// mtime sets each file at paths, and every file under a folder among them, to
// the Unix time at, the commit's: GoReleaser's nfpm puts each file's own time
// from disk into the .rpm, whatever its mtime settings say, so a file checked
// out or downloaded in each of the two builds makes the two .rpm differ. A
// path that is not there is passed over, as a snapshot made where no engine
// was built has no .tools/engine.
func mtime(at string, paths []string, o, e *lines) int {
	secs, err := strconv.ParseInt(at, 10, 64)
	if err != nil {
		e.f("mtime: %q is not a Unix time: %v\n", at, err)
		return 2
	}
	t, n := time.Unix(secs, 0), 0
	for _, p := range paths {
		err := filepath.WalkDir(p, func(path string, d fs.DirEntry, err error) error { //nolint:gosec // the release's own files, which the Taskfile names
			if err != nil || d.IsDir() {
				return err
			}
			n++
			return os.Chtimes(path, t, t) //nolint:gosec // a file of the release's own checkout, in a runner's throwaway workspace
		})
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			e.f("mtime: %v\n", err)
			return 1
		}
	}
	o.f("mtime: %d files at %s\n", n, t.UTC().Format(time.RFC3339))
	return 0
}
