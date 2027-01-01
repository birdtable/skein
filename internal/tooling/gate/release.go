package main

import (
	"bytes"
	"errors"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"

	filewrite "github.com/birdtable/go-files/write" // the package's tests have a write of their own
)

// The release task's reads of the tree, and the install's rename: what scripts/release and scripts/install did with find, grep, cp
// and mv. The Taskfile runs git, changie and skein and hands the helper what
// they printed; the helper starts nothing.

// releaseVersion is a release's version: vX.Y.Z, or a release candidate of it, vX.Y.Z-rc.N.
func releaseVersion() *regexp.Regexp {
	return regexp.MustCompile(`^v[0-9]+\.[0-9]+\.[0-9]+(-rc\.[0-9]+)?$`)
}

// candidate is whether v is a release candidate, vX.Y.Z-rc.N: its batch keeps the change files,
// which the release's own batch takes, so v's notes hold every change since the last release.
func candidate(v string) bool { return strings.Contains(v, "-rc.") }

// version is 0 for a vX.Y.Z or a vX.Y.Z-rc.N, and 1, saying so, for anything else.
func version(v string, o *lines) int {
	if releaseVersion().MatchString(v) {
		return 0
	}
	o.f("release: %s is not vX.Y.Z or vX.Y.Z-rc.N\n", v)
	return 1
}

// releaseState prints where the release of v stands in the tree at root:
// entry when CHANGELOG.md holds its section and no change file waits under
// .changes/unreleased; rebatch, then the waiting files, when it holds the
// section and change files came after the batch; batch when it does
// not hold it and a change file waits; none when neither. A release
// candidate's batch keeps the change files for the release's own, so it is
// entry whatever waits.
func releaseState(root, v string, o, e *lines) int {
	log, err := readFile(filepath.Join(root, "CHANGELOG.md"))
	if err != nil {
		e.f("release: %v\n", err)
		return 1
	}
	entry := false
	for l := range strings.SplitSeq(string(log), "\n") {
		entry = entry || strings.HasPrefix(l, "## "+v+" ")
	}
	files, err := filepath.Glob(filepath.Join(root, ".changes", "unreleased", "*.yaml"))
	if err != nil {
		e.f("release: %v\n", err)
		return 1
	}
	switch {
	case entry && len(files) > 0 && !candidate(v):
		names := make([]string, len(files))
		for i, f := range files {
			names[i] = filepath.ToSlash(filepath.Join(".changes", "unreleased", filepath.Base(f)))
		}
		o.f("rebatch %s\n", strings.Join(names, " "))
	case entry:
		o.f("entry\n")
	case len(files) > 0:
		o.f("batch\n")
	default:
		o.f("none\n")
	}
	return 0
}

// rebatch merges change files that came after v's batch into the batch
// batch is what changie batch --dry-run printed for them, v's heading
// and then their lines, and the lines go after the last line of
// .changes/<v>.md, whose heading and opening, a person's words, stay as they
// are. The files are then removed, as changie's batch removes the ones it
// takes; each must be a change file under .changes/unreleased. CHANGELOG.md is
// changie merge's to write again.
func rebatch(root, v string, batch io.Reader, files []string, o, e *lines) int {
	fail := func(format string, a ...any) int { e.f("release: "+format+"\n", a...); return 1 }
	for _, f := range files {
		if path.Dir(f) != ".changes/unreleased" || path.Ext(f) != ".yaml" {
			return fail("%s is not a change file under .changes/unreleased, so nothing is merged", f)
		}
	}
	if len(files) == 0 {
		return fail("no change file was named to merge into %s's batch", v)
	}
	b, err := io.ReadAll(batch)
	if err != nil {
		return fail("%v", err)
	}
	head, body, _ := strings.Cut(strings.TrimLeft(string(b), "\n"), "\n")
	body = strings.Trim(body, "\n")
	if !strings.HasPrefix(head, "## "+v+" ") || body == "" {
		return fail("changie's batch of the files that came after %s's batch is not %s's heading and its lines:\n%s", v, v, b)
	}
	name := filepath.Join(root, ".changes", v+".md")
	old, err := readFile(name)
	if err != nil {
		return fail("CHANGELOG.md holds %s's entry and %v, so there is no batch to merge into", v, err)
	}
	kept := strings.TrimRight(string(old), "\n")
	last := kept[strings.LastIndex(kept, "\n")+1:]
	gap := "\n"
	if !strings.HasPrefix(last, "- ") {
		gap = "\n\n" // after a paragraph, the list starts as a list of its own
	}
	if err := os.WriteFile(name, []byte(kept+gap+body), 0o600); err != nil { //nolint:gosec // .changes/<version>.md in the clone the task runs in
		return fail("%v", err)
	}
	dir, err := os.OpenRoot(filepath.Join(root, ".changes", "unreleased"))
	for _, f := range files {
		if err == nil {
			err = dir.Remove(path.Base(f)) // a name in the folder, checked above, and the root holds it there
		}
	}
	if dir != nil {
		err = errors.Join(err, dir.Close())
	}
	if err != nil {
		return fail("%v", err)
	}
	o.f("release: merged %d change files that came after the batch into .changes/%s.md, after its last line, keeping its heading and opening: %s\n", len(files), v, strings.Join(files, " "))
	return 0
}

// clearNone removes the markers under .changes/none that said a change owed
// no change file: a release has batched the files, and they have done their
// work. A folder that is not there is nothing to clear.
func clearNone(root string, e *lines) int {
	files, err := filepath.Glob(filepath.Join(root, ".changes", "none", "*.md"))
	for _, f := range files {
		if err == nil {
			err = os.Remove(f)
		}
	}
	if err != nil {
		e.f("release: %v\n", err)
		return 1
	}
	return 0
}

// remove removes each file, going on past one it can't, and is 1 when one is
// still there for it. A file that is not there is no error.
func remove(paths []string, e *lines) int {
	code := 0
	for _, p := range paths {
		if err := os.Remove(p); err != nil && !errors.Is(err, fs.ErrNotExist) { //nolint:gosec // the files the Taskfile names
			e.f("remove: %v\n", err)
			code = 1
		}
	}
	return code
}

// install writes src into dir under a temporary name beside the old binary
// and renames it over that one: a hook that runs the installed binary sees
// the old file or the new one, never neither, and never half a file: a copy
// in place was run half-written and killed, and a remove then copy left a
// moment with none, where every push gate refused (scripts/install).
// Windows refuses that rename over a running program. There write.Swap moves
// the old one aside and the new one in: still never half a file, but between
// its two moves the name holds none.
func install(src, dir string, o, e *lines) int {
	name := filepath.Base(src)
	err := os.MkdirAll(dir, 0o750) //nolint:gosec // the install folder, $GOBIN or ~/go/bin, as the Taskfile names it
	var tmp *os.File
	if err == nil {
		tmp, err = os.CreateTemp(dir, "."+name+".*")
	}
	if err != nil {
		e.f("install: %v\n", err)
		return 1
	}
	in, err := os.Open(src) //nolint:gosec // the binary the build task wrote, named by the Taskfile
	if err == nil {
		var b bytes.Buffer
		if _, err = io.Copy(&b, in); err == nil {
			_, err = tmp.Write(b.Bytes())
		}
		if cerr := in.Close(); err == nil {
			err = cerr
		}
	}
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Chmod(tmp.Name(), 0o755) //nolint:gosec // a program every account on PATH runs
	}
	if err == nil {
		err = replace(tmp.Name(), filepath.Join(dir, name))
	}
	if err != nil {
		_ = os.Remove(tmp.Name()) //nolint:errcheck,gosec // the temp file in the install folder; the rename's error is the one to tell
		e.f("install: %v\n", err)
		return 1
	}
	o.f("install: %s\n", filepath.Join(dir, name))
	return 0
}

// replace renames from over to, and where that is refused swaps them, keeping
// the old file beside them under from's name, which no other install takes.
// One kept by an earlier install goes once it has ended, at a later one.
func replace(from, to string) error {
	kept := filepath.Join(filepath.Dir(to), "."+filepath.Base(to)+".")
	old, _ := filepath.Glob(kept + "*.old") //nolint:errcheck // the pattern is the program's name, well formed
	for _, p := range old {
		_ = os.Remove(p) //nolint:errcheck,gosec // our own kept files; one still running refuses, and waits
	}
	err := os.Rename(from, to) //nolint:gosec // into the install folder the Taskfile names
	if err == nil {
		return nil
	}
	if serr := filewrite.Swap(to, from, from+".old", filewrite.NoSync()); serr != nil {
		return errors.Join(err, serr)
	}
	return nil
}
