package main

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
)

// overlay writes file, the overlay go build -overlay reads (B-719): every file of the built
// page, from, at the same path under to, where the binary embeds it, and every file an older
// embed left under to, but its placeholder.txt, taken out. A binary built with it carries the
// page and nothing else of to's, and nothing is written under to. gate embed's copy wrote
// there while go build, vet, test and list compiled the package that embeds it in the same
// fan-out, and they read a folder half written.
func overlay(from, to, file string, o, e *lines) int {
	for _, f := range []string{"index.html", "project.html"} {
		if _, err := os.Stat(filepath.Join(from, f)); err != nil {
			e.f("overlay: %s has no %s; build the page first: npm --prefix site run build\n", from, f)
			return 1
		}
	}
	replace, n, err := overlayOf(from, to)
	if err == nil {
		var b []byte
		if b, err = json.MarshalIndent(struct{ Replace map[string]string }{replace}, "", "  "); err == nil {
			if err = os.MkdirAll(filepath.Dir(file), 0o750); err == nil { //nolint:gosec // the path is the one the build names for its own overlay
				err = os.WriteFile(file, append(b, '\n'), 0o600) //nolint:gosec // the path is the one the build names for its own overlay
			}
		}
	}
	if err != nil {
		e.f("overlay: %v\n", err)
		return 1
	}
	o.f("overlay: the page, %d files, in %s for go build -overlay; nothing written in %s\n", n, file, to)
	return 0
}

// overlayOf is the overlay's Replace map, by absolute path, and how many of the page's files
// it carries: each file under from at its path under to, and each other file under to but
// its placeholder.txt mapped to "", which go reads as deleted.
func overlayOf(from, to string) (map[string]string, int, error) {
	wd, err := os.Getwd()
	if err != nil {
		return nil, 0, err
	}
	abs := func(p string) string {
		if filepath.IsAbs(p) {
			return filepath.Clean(p)
		}
		return filepath.Join(wd, p)
	}
	replace := map[string]string{}
	err = filepath.WalkDir(to, func(p string, d fs.DirEntry, err error) error {
		switch {
		case err != nil && p == to && errors.Is(err, fs.ErrNotExist):
			return fs.SkipAll
		case err != nil:
			return err
		case d.IsDir() || filepath.Join(to, "placeholder.txt") == p:
			return nil
		}
		replace[abs(p)] = ""
		return nil
	})
	if err != nil {
		return nil, 0, err
	}
	n := 0
	err = filepath.WalkDir(from, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, err := filepath.Rel(from, p)
		if err != nil {
			return err
		}
		replace[abs(filepath.Join(to, rel))] = abs(p)
		n++
		return nil
	})
	if err != nil {
		return nil, 0, err
	}
	return twins(replace, abs(to)), n, nil
}

// twins adds to replace each key under to at to's path with its links resolved, where that
// differs: go matches an overlay's keys against the folder as it reads its own working
// directory, which is the path as given when $PWD names it and the resolved one when it does
// not (/tmp is /private/tmp on a Mac), so the overlay names both.
func twins(replace map[string]string, to string) map[string]string {
	resolved, err := filepath.EvalSymlinks(to)
	if err != nil || resolved == to {
		return replace
	}
	for k, v := range replace {
		if rel, err := filepath.Rel(to, k); err == nil && filepath.IsLocal(rel) {
			replace[filepath.Join(resolved, rel)] = v
		}
	}
	return replace
}
