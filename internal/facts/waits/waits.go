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
	"time"

	"github.com/birdtable/go-files/lock"
	fwrite "github.com/birdtable/go-files/write"

	"github.com/birdtable/skein/internal/kernel/paths"
)

// File is the record's name in the project's folder of the state.
const File = "waits.json"

// A Wait is an agent's ask to be told once when a CI run of Repo ends: run
// Run, or the first run on branch or tag Ref made at or after Since. It is
// given up at Until, told as unseen.
type Wait struct {
	Agent string `json:"agent"`
	Repo  string `json:"repo"`
	// Run is the forge's id of the run waited on, "" for a wait on Ref.
	Run string `json:"run,omitempty"`
	Ref string `json:"ref,omitempty"`
	// Since is when the wait was asked.
	Since time.Time `json:"since"`
	Until time.Time `json:"until"`
	// Created is when the forge made the run a Run wait names, which may be
	// long before Since: a read of the runs made since Since misses it.
	Created time.Time `json:"created,omitzero"`
}

// Same is whether w and o ask for the same thing.
func (w Wait) Same(o Wait) bool {
	return w.Agent == o.Agent && w.Repo == o.Repo && w.Run == o.Run && w.Ref == o.Ref
}

// From is the time a read of the runs must reach back to for w to find its
// run: the run's own creation time for a wait on a run, else Since.
func (w Wait) From() time.Time {
	if w.Run != "" && !w.Created.IsZero() {
		return w.Created
	}
	return w.Since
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
	if w.Agent == "" || w.Repo == "" || (w.Run == "") == (w.Ref == "") || w.Since.IsZero() || !w.Until.After(w.Since) {
		return fmt.Errorf("a wait names an agent, a repo, a run or a ref and a span of time: %+v", w)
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
