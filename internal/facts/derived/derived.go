// Package derived keeps what skein measures of a fleet and measures again
// on its next pass (the weight of its agents' folders, the world a round
// read, how far its history is taken in) as files of skein's cache folder,
// <cache>/<fleet>/<name>. None of it is a fact: a file lost or never
// written is read as not measured, and the next pass writes it again, so it
// never sits beside the databases as a second truth.
package derived

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	filewrite "github.com/birdtable/go-files/write"
	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// ErrNoCache is a Dirs that names no cache folder.
var ErrNoCache = errors.New("skein's cache folder is not known")

// path is name's file of fleet in d's cache folder.
func path(d paths.Dirs, fleet, name string) (string, error) {
	switch {
	case !paths.IsName(fleet):
		return "", fmt.Errorf("%q is not a project skein.toml allows", fleet)
	case d.Cache == "":
		return "", ErrNoCache
	}
	return filepath.Join(d.Cache, fleet, name), nil
}

// Keep writes v as name of fleet, whole or not at all.
func Keep(d paths.Dirs, fleet, name string, v any) error {
	p, err := path(d, fleet, name)
	if err != nil {
		return err
	}
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	return filewrite.File(p, b, filewrite.Mode(0o600))
}

// Read reads name of fleet into v; one never kept is fs.ErrNotExist.
func Read(d paths.Dirs, fleet, name string, v any) error {
	p, err := path(d, fleet, name)
	if err != nil {
		return err
	}
	b, err := os.ReadFile(p) //nolint:gosec // skein's own cache file, its name the caller's constant
	if err != nil {
		return err
	}
	if err := json.Unmarshal(b, v); err != nil {
		return fmt.Errorf("%s of %s in skein's cache: %w", name, fleet, err)
	}
	return nil
}

// Drop removes name of fleet; one never kept is no error.
func Drop(d paths.Dirs, fleet, name string) error {
	p, err := path(d, fleet, name)
	if err != nil {
		return err
	}
	if err := os.Remove(p); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// Port is the measures under Dirs' cache folder as the spec.Measures port:
// the Orchestrator's code reaches them there and imports no facts/derived.
type Port struct{ Dirs paths.Dirs }

var _ spec.Measures = Port{}

// KeepMeasure is Keep.
func (p Port) KeepMeasure(fleet, name string, v any) error { return Keep(p.Dirs, fleet, name, v) }

// ReadMeasure is Read.
func (p Port) ReadMeasure(fleet, name string, v any) error { return Read(p.Dirs, fleet, name, v) }

// DropMeasure is Drop.
func (p Port) DropMeasure(fleet, name string) error { return Drop(p.Dirs, fleet, name) }

// Register wires the measures under each cache folder as the build's.
func Register() func() {
	return spec.RegisterMeasures(func(cache string) spec.Measures { return Port{Dirs: paths.Dirs{Cache: cache}} })
}
