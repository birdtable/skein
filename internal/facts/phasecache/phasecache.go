// Package phasecache keeps the phase file as a project's remote last gave
// it, and when: one file a project, cache/phase.json in its state folder,
// with this package its one writer. It judges neither: domain/phase says
// whether what is kept is young enough, and what it means.
package phasecache

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"time"

	"github.com/birdtable/go-files/write"

	"github.com/birdtable/skein/internal/kernel/fingerprint"
	"github.com/birdtable/skein/internal/kernel/paths"
)

// Kept is cache/phase.json: what was read, and when.
type Kept struct {
	At   time.Time       `json:"at"`
	Body json.RawMessage `json:"body"`
}

// Path is <state>/<project>/cache/phase.json, in d's state folder.
func Path(d paths.Dirs, project string) (string, error) {
	b, err := d.Agent(project, "x")
	if err != nil {
		return "", err
	}
	return filepath.Join(filepath.Dir(filepath.Dir(b)), "cache", "phase.json"), nil
}

// kept holds each phase cache file as it was read, by path, until the
// file's stat moves (the same rule as the config's): a hook's answer
// reads it on every tool call, and a write of it (Write) moves it.
var kept fingerprint.Kept[string, Kept] //nolint:gochecknoglobals // one cache for the process, safe for several goroutines

// errNone is a cache file that is missing or holds no read.
var errNone = errors.New("no phase cache")

// readFile reads a kept file; a test removes it once read.
var readFile = os.ReadFile //nolint:gochecknoglobals // the test's seam

// Read is what the file at path keeps, false where it is missing or holds
// no read.
func Read(path string) (Kept, bool) {
	c, err := kept.Get(path, func(began time.Time) (Kept, fingerprint.Print, error) {
		before := fingerprint.Begin(os.Stat, began, []string{path})
		take := func() fingerprint.Print { return before.Take(nil) }
		b, err := readFile(path)
		if err != nil {
			return Kept{}, take(), errNone
		}
		var c Kept
		if json.Unmarshal(b, &c) != nil || c.At.IsZero() {
			return Kept{}, take(), errNone
		}
		return c, take(), nil
	})
	return c, err == nil
}

// Write keeps c at path, whole or not at all: a reader finds the read
// before it or this one.
func Write(path string, c Kept) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	b, err := json.Marshal(c)
	if err != nil {
		return err
	}
	return write.File(path, append(b, '\n'), write.Mode(0o600))
}
