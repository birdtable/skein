package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"time"

	"github.com/birdtable/go-files/lock"
	filewrite "github.com/birdtable/go-files/write"
)

// tools copies each program the Taskfile names, as go tool -n names it in
// the shared build cache, into dir under its own name. Other checkouts' builds
// write that cache, and an exec of a file another process holds open for
// writing fails "text file busy" on Linux, so the members run these
// copies instead. A copy already the same is left alone; any other is written
// beside and takes the old one's name, so a run executing the old one keeps it
// and none ever executes a file half written. Two runs in one clone replace
// one at a time.
func tools(ctx context.Context, dir string, progs []string, e *lines) int {
	if err := os.MkdirAll(dir, 0o750); err != nil { //nolint:gosec // the clone's .tools/bin, as the Taskfile names it
		e.f("gate tools: %v\n", err)
		return 1
	}
	for _, p := range progs {
		if err := copyProgram(ctx, p, filepath.Join(dir, filepath.Base(p))); err != nil {
			e.f("gate tools: %v\n", err)
			return 1
		}
	}
	return 0
}

// toolsWait is how long a run waits for another that replaces a tool here.
const toolsWait = 2 * time.Minute

// copyProgram has dst hold src's bytes. Only a dst that does not is locked for, and it is read again
// once the lock is held: the run before this one may have replaced it, and may be running it by now.
func copyProgram(ctx context.Context, src, dst string) error {
	b, err := readFile(src)
	if err != nil || holds(dst, b) {
		return err
	}
	ctx, stop := context.WithTimeout(ctx, toolsWait)
	defer stop()
	l, err := lock.Wait(ctx, filepath.Join(filepath.Dir(dst), ".lock"), "")
	if err != nil {
		return err
	}
	if !holds(dst, b) {
		err = replaceProgram(dst, b)
	}
	return errors.Join(err, l.Release())
}

// holds is whether the file at path is b.
func holds(path string, b []byte) bool {
	have, err := readFile(path)
	return err == nil && bytes.Equal(have, b)
}

// replaceProgram writes b beside dst and gives it dst's name.
func replaceProgram(dst string, b []byte) error {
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
		err = takeName(tmp, dst)
	}
	if err != nil {
		_ = os.Remove(tmp) //nolint:errcheck,gosec // the temp file beside the clone's .tools/bin, gone or never made
	}
	return err
}

// takeName gives the file at tmp dst's name, in one rename. A system that renames nothing over a
// program that runs has the old one moved aside first (go-files' Swap), where the next replacement
// removes it once it has ended.
func takeName(tmp, dst string) error {
	aside := filepath.Join(filepath.Dir(dst), "."+filepath.Base(dst)+".old-")
	old, err := filepath.Glob(aside + "*")
	if err != nil {
		return err
	}
	for _, f := range old {
		_ = os.Remove(f) //nolint:errcheck,gosec // beside the clone's own copy; one that still runs stays until the next time
	}
	refused := os.Rename(tmp, dst) //nolint:gosec // into the clone's .tools/bin, as the Taskfile names it
	if refused == nil {
		return nil
	}
	if err := filewrite.Swap(dst, tmp, aside+filepath.Base(tmp), filewrite.NoSync()); err != nil {
		return errors.Join(refused, err)
	}
	return nil
}
