package transcript

import (
	"errors"
	"io/fs"
	"path/filepath"
	"sort"
	"strings"

	"github.com/birdtable/skein/internal/kernel/folder"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// List is the transcripts in every folder of dirs: the sessions' own and,
// apart, each one's subagents, sorted by path. A folder that is not there
// holds none; one that will not list is the error. Folders are one where
// they resolve to one: a config home whose projects folder links to
// another's lists its transcripts once, not twice.
func List(dirs []string) (main, subs []spec.TranscriptEntry, err error) {
	return list(dirs, true)
}

// Mains are the sessions' own transcripts in dirs, as List lists them, with
// no subagents folder read: a subagents folder that will not list is no
// error here.
func Mains(dirs []string) ([]spec.TranscriptEntry, error) {
	main, _, err := list(dirs, false)
	return main, err
}

// list is List, reading each session's subagents folder where withSubs.
func list(dirs []string, withSubs bool) (main, subs []spec.TranscriptEntry, err error) {
	seen := map[string]bool{}
	for _, d := range dirs {
		where := d
		if r, err := filepath.EvalSymlinks(d); err == nil {
			where = r
		}
		if seen[where] {
			continue
		}
		seen[where] = true
		m, s, e := listFolder(d, withSubs)
		main, subs, err = append(main, m...), append(subs, s...), errors.Join(err, e)
	}
	byPath := func(s []spec.TranscriptEntry) func(i, j int) bool {
		return func(i, j int) bool { return s[i].Path < s[j].Path }
	}
	sort.Slice(main, byPath(main))
	sort.Slice(subs, byPath(subs))
	return main, subs, err
}

// listFolder is the transcripts of the one folder d, and, where withSubs,
// of each session's subagents folder in it.
func listFolder(d string, withSubs bool) (main, subs []spec.TranscriptEntry, err error) {
	entries, err := folder.Entries(d)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	for _, en := range entries {
		name := en.Name()
		if !en.IsDir() {
			if e, ok := entryOf(d, en); ok {
				main = append(main, e)
			}
			continue
		}
		if !withSubs {
			continue
		}
		sub := filepath.Join(d, name, "subagents")
		files, e := folder.Entries(sub)
		if errors.Is(e, fs.ErrNotExist) {
			continue
		}
		if e != nil {
			// listed in part: said, so a caller sweeping by the listing
			// skips it and takes no file in it for one Claude swept
			err = errors.Join(err, e)
			continue
		}
		for _, f := range files {
			if e, ok := entryOf(sub, f); ok {
				subs = append(subs, e)
			}
		}
	}
	return main, subs, err
}

// entryOf is en in dir as a listing's entry, false for a file that is no
// transcript or that went before it was read.
func entryOf(dir string, en fs.DirEntry) (spec.TranscriptEntry, bool) {
	if en.IsDir() || !strings.HasSuffix(en.Name(), ".jsonl") {
		return spec.TranscriptEntry{}, false
	}
	info, err := en.Info()
	if err != nil {
		return spec.TranscriptEntry{}, false
	}
	return spec.TranscriptEntry{Path: filepath.Join(dir, en.Name()), Mod: info.ModTime(), Size: info.Size()}, true
}
