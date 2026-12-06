package main

import (
	"bytes"
	"os"
	"path/filepath"
)

// tools copies each program the Taskfile names, as go tool -n names it in
// the shared build cache, into dir under its own name. Other checkouts' builds
// write that cache, and an exec of a file another process holds open for
// writing fails "text file busy" on Linux (#3816), so the members run these
// copies instead. A copy already the same is left alone; any other is written
// beside and renamed over, so a run executing the old one keeps it and none
// ever executes a file half written.
func tools(dir string, progs []string, e *lines) int {
	if err := os.MkdirAll(dir, 0o750); err != nil { //nolint:gosec // the clone's .tools/bin, as the Taskfile names it
		e.f("gate tools: %v\n", err)
		return 1
	}
	for _, p := range progs {
		if err := copyProgram(p, filepath.Join(dir, filepath.Base(p))); err != nil {
			e.f("gate tools: %v\n", err)
			return 1
		}
	}
	return 0
}

// copyProgram writes src's bytes to dst in one rename, unless dst holds them.
func copyProgram(src, dst string) error {
	b, err := readFile(src)
	if err != nil {
		return err
	}
	if have, err := readFile(dst); err == nil && bytes.Equal(have, b) {
		return nil
	}
	f, err := os.CreateTemp(filepath.Dir(dst), "."+filepath.Base(dst)+".*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	_, err = f.Write(b)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Chmod(tmp, 0o755) //nolint:gosec // a program the members run, beside the Taskfile's .tools/bin
	}
	if err == nil {
		err = os.Rename(tmp, dst) //nolint:gosec // into the clone's .tools/bin, as the Taskfile names it
	}
	if err != nil {
		_ = os.Remove(tmp) //nolint:errcheck,gosec // the temp file beside the clone's .tools/bin, gone or never made
	}
	return err
}
