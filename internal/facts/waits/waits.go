// Package waits owns <state>/<project>/waits.json: the CI runs an agent has
// asked to be told of when they end (#3591). A wait names a repo and one run
// by its id, or a branch or tag, from when it was asked until a time it is
// given up. It takes the file's lock, changes it and writes it again whole;
// whether a run has ended is the watch's to read, and this package is the
// file's one writer.
package waits

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"

	"github.com/birdtable/go-files/lock"
	fwrite "github.com/birdtable/go-files/write"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// File is the record's name in the project's folder of the state.
const File = "waits.json"

// A Wait is spec's.
type Wait = spec.Wait

// Record is spec.WaitRecord on each project's file under Dirs.
type Record struct{ Dirs paths.Dirs }

// PutWait is Put.
func (r Record) PutWait(ctx context.Context, project string, w Wait) error {
	return Put(ctx, r.Dirs, project, w)
}

// RemoveWait is Remove.
func (r Record) RemoveWait(ctx context.Context, project string, w Wait) error {
	return Remove(ctx, r.Dirs, project, w)
}

// Waits is List.
func (r Record) Waits(_ context.Context, project string) ([]Wait, error) {
	return List(r.Dirs, project)
}

// Path is project's record under d's state folder.
func Path(d paths.Dirs, project string) (string, error) {
	b, err := d.Binding(project, "x")
	if err != nil {
		return "", err
	}
	return filepath.Join(filepath.Dir(filepath.Dir(filepath.Dir(b))), File), nil
}

// Put records w, replacing the wait that asks for the same thing.
func Put(ctx context.Context, d paths.Dirs, project string, w Wait) error {
	if err := w.Check(); err != nil {
		return err
	}
	return change(ctx, d, project, func(all []Wait) []Wait {
		all = slices.DeleteFunc(all, w.Same)
		return append(all, w)
	})
}

// Remove drops the wait that asks for what w does, none when there is none.
func Remove(ctx context.Context, d paths.Dirs, project string, w Wait) error {
	return change(ctx, d, project, func(all []Wait) []Wait { return slices.DeleteFunc(all, w.Same) })
}

// List is project's waits, oldest first. A record that does not decode is an
// error and none of its waits are returned, never read as a record with no
// waits (R5).
func List(d paths.Dirs, project string) ([]Wait, error) {
	path, err := Path(d, project)
	if err != nil {
		return nil, err
	}
	return read(path)
}

func read(path string) ([]Wait, error) {
	b, err := os.ReadFile(path) //nolint:gosec // skein's own state folder
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil, nil
	case err != nil:
		return nil, err
	}
	var all []Wait
	if err := json.Unmarshal(b, &all); err != nil {
		return nil, fmt.Errorf("%s does not decode: %w", path, err)
	}
	return all, nil
}

func change(ctx context.Context, d paths.Dirs, project string, f func([]Wait) []Wait) error {
	path, err := Path(d, project)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	held, err := lock.Wait(ctx, path+".lock", "")
	if err != nil {
		return err
	}
	defer held.Release() //nolint:errcheck // the write's error is the one returned
	all, err := read(path)
	if err != nil {
		return err
	}
	all = f(all)
	slices.SortStableFunc(all, func(a, b Wait) int { return a.Since.Compare(b.Since) })
	out, err := json.Marshal(all)
	if err != nil {
		return err
	}
	if err := fwrite.File(path, out); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	return nil
}
