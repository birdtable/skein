// Package noloss says whether an upgrade lost anything of a state folder
// (12.1 principle 9, 13.1): it compares the folder before and after and
// returns each difference by name, and an empty list is the claim of no
// loss. What it holds:
//
//   - runs.jsonl is only appended to: the file before is the file after's
//     first lines, byte for byte and in order. #3442 chains runs.jsonl
//     itself, so there is no other ledger to find its lines in.
//   - every spool day file (events/*.jsonl) is byte-identical, or, closed
//     and compressed by the upgrade, the same bytes once gunzipped.
//   - no file that was there before is gone.
//   - every config record resolves: an agent's config/started names a
//     config/<hash>.json there, and each record's hash is its own name.
//   - every new file is one the caller allows.
//
// Whether every spool line is an event row of the index is not held here:
// it needs an index fed from the folder, and the spool's byte identity
// already says no line was lost from the source the index is rebuilt from.
package noloss

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
)

// Compare is every difference between the state folder before and after
// an upgrade that is a loss, each naming its file, sorted; allowed are the
// path.Match patterns, slash-separated and relative to the folder, of the
// files the upgrade may create. An error is a folder that could not be read.
func Compare(before, after string, allowed []string) ([]string, error) {
	old, err := files(before)
	if err != nil {
		return nil, err
	}
	now, err := files(after)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, rel := range slices.Sorted(maps.Keys(old)) {
		out = append(out, kept(rel, old[rel], now)...)
	}
	for _, rel := range slices.Sorted(maps.Keys(now)) {
		if _, was := old[rel]; was || compressedDay(rel, old) {
			continue
		}
		if !matches(rel, allowed) {
			out = append(out, rel+": a new file the upgrade may not create")
		}
	}
	out = append(out, unresolved(now)...)
	slices.Sort(out)
	return out, nil
}

// kept is what was lost of the file rel, whose bytes were b, in now.
func kept(rel string, b []byte, now map[string][]byte) []string {
	a, there := now[rel]
	switch {
	case !there && isDay(rel):
		gz, closed := now[rel+".gz"]
		if !closed {
			return []string{rel + ": gone"}
		}
		plain, err := gunzip(gz)
		if err != nil {
			return []string{rel + ".gz: " + err.Error()}
		}
		if !bytes.Equal(plain, b) {
			return []string{rel + ".gz: rewritten when closed, " + digest(b) + " before, " + digest(plain) + " after"}
		}
	case !there:
		return []string{rel + ": gone"}
	case path.Base(rel) == "runs.jsonl":
		return appended(rel, b, a)
	case isDay(rel) && !bytes.Equal(a, b):
		return []string{rel + ": rewritten, " + digest(b) + " before, " + digest(a) + " after"}
	}
	return nil
}

// appended is a fault where after does not begin with before's lines, byte
// for byte and in order, naming the first line that differs.
func appended(rel string, before, after []byte) []string {
	if bytes.HasPrefix(after, before) && (len(before) == 0 || before[len(before)-1] == '\n') {
		return nil
	}
	old, now := lines(before), lines(after)
	for i, l := range old {
		if i >= len(now) {
			return []string{fmt.Sprintf("%s: %d lines before, %d after: line %d on is gone", rel, len(old), len(now), i+1)}
		}
		if l != now[i] {
			return []string{fmt.Sprintf("%s: line %d of %d before is not line %d after: a line was dropped or rewritten", rel, i+1, len(old), i+1)}
		}
	}
	return []string{rel + ": the last line before had no newline and was written on after"}
}

// unresolved are the config records in now that do not resolve.
func unresolved(now map[string][]byte) []string {
	var out []string
	for _, rel := range slices.Sorted(maps.Keys(now)) {
		dir, name := path.Split(rel)
		if path.Base(dir) != "config" {
			continue
		}
		switch {
		case name == "started":
			hash, _, _ := strings.Cut(string(now[rel]), "\n") // the flags line after it names no file (G-052)
			hash = strings.TrimSpace(hash)
			if _, ok := now[dir+hash+".json"]; !ok {
				out = append(out, fmt.Sprintf("%s: names %q, and %s%s.json is not there", rel, hash, dir, hash))
			}
		case strings.HasSuffix(name, ".json"):
			var rec struct {
				Hash string `json:"hash"`
			}
			if err := json.Unmarshal(now[rel], &rec); err != nil || rec.Hash != strings.TrimSuffix(name, ".json") {
				out = append(out, fmt.Sprintf("%s: a config record whose hash is %q, not its name", rel, rec.Hash))
			}
		}
	}
	return out
}

// files are the regular files under root, by slash path relative to it.
func files(root string) (map[string][]byte, error) {
	out := map[string][]byte{}
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || !d.Type().IsRegular() {
			return err
		}
		b, err := os.ReadFile(p) //nolint:gosec // a state folder the test made
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return err
		}
		out[filepath.ToSlash(rel)] = b
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("the state folder %s can't be read: %w", root, err)
	}
	return out, nil
}

// isDay is whether rel is a spool day file, <scope>/events/<day>.jsonl.
func isDay(rel string) bool {
	dir, name := path.Split(rel)
	return path.Base(dir) == "events" && strings.HasSuffix(name, ".jsonl")
}

// compressedDay is whether rel is a day file of old, closed and compressed.
func compressedDay(rel string, old map[string][]byte) bool {
	plain, ok := strings.CutSuffix(rel, ".gz")
	_, was := old[plain]
	return ok && was && isDay(plain)
}

func matches(rel string, patterns []string) bool {
	return slices.ContainsFunc(patterns, func(p string) bool { ok, err := path.Match(p, rel); return err == nil && ok })
}

func gunzip(b []byte) ([]byte, error) {
	r, err := gzip.NewReader(bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	return io.ReadAll(r)
}

// lines are b's lines, each with its newline, the last without one if b
// does not end in one.
func lines(b []byte) []string {
	out := strings.SplitAfter(string(b), "\n")
	if out[len(out)-1] == "" {
		out = out[:len(out)-1]
	}
	return out
}

func digest(b []byte) string {
	s := sha256.Sum256(b)
	return "sha256:" + hex.EncodeToString(s[:6])
}
