package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

// The scripts these replace (#3450 B1) were shell; each is Go here, so the
// gate runs the same on every system and the helper still starts nothing:
// the Taskfile runs git, go and go-licenses and hands the helper what they
// printed.

// linktmp makes a folder reached through a link, in skein's state folder
// outside every clone, and prints the link: TMPDIR for the tests a linked
// temp folder broke (B-670), as macOS's /var is a link to /private/var. Each
// run has a folder of its own (linkIn), so another run's leftovers, or a run
// beside it, never turn it red nor lose their files to it; linkdone removes
// it when the run's tests end.
func linktmp(o, e *lines) int {
	state, err := stateFolder()
	if err == nil {
		var link string
		if link, err = linkIn(filepath.Join(state, "gate", "linked")); err == nil {
			o.f("%s\n", link)
			return 0
		}
	}
	e.f("gate linktmp: %v\n", err)
	return 1
}

// linkdone removes the folder linktmp made for link, and nothing else.
func linkdone(link string, e *lines) int {
	state, err := stateFolder()
	if err == nil {
		err = linkDone(filepath.Join(state, "gate", "linked"), link)
	}
	if err != nil {
		e.f("gate linkdone: %v\n", err)
		return 1
	}
	return 0
}

// linkIn makes a run's folder under root, root/run-<random>, holding real
// and link, a link to real, and is the link's path. Nothing else under root
// is read or removed.
func linkIn(root string) (string, error) {
	if err := os.MkdirAll(root, 0o700); err != nil {
		return "", err
	}
	run, err := os.MkdirTemp(root, "run-")
	if err != nil {
		return "", err
	}
	target, link := filepath.Join(run, "real"), filepath.Join(run, "link")
	if err = os.Mkdir(target, 0o700); err == nil {
		if err = os.Symlink(target, link); err == nil {
			return link, nil
		}
	}
	return "", errors.Join(err, os.RemoveAll(run))
}

// linkDone removes the run folder that holds link, which must be one linkIn
// made under root (root/run-*/link): any other path is refused and nothing
// is removed, so a run never removes a sibling's folder. A folder a test
// left unreadable (mode 000) is opened first, so the run's folder goes whole.
func linkDone(root, link string) error {
	run := filepath.Dir(link)
	if filepath.Base(link) != "link" || filepath.Dir(run) != filepath.Clean(root) || !strings.HasPrefix(filepath.Base(run), "run-") {
		return fmt.Errorf("%s is no run's link under %s, so nothing is removed", link, root)
	}
	// everything below goes through root, opened once, by the run's own name: nothing outside it
	r, err := os.OpenRoot(root)
	if err != nil {
		return err
	}
	name := filepath.Base(run)
	// each folder is opened before WalkDir reads it, so one a test left mode 000 is walked too
	walked := fs.WalkDir(r.FS(), name, func(p string, d fs.DirEntry, err error) error {
		if err != nil || !d.IsDir() {
			return err
		}
		return r.Chmod(p, 0o700)
	})
	return errors.Join(walked, r.RemoveAll(name), r.Close())
}

// stampFile is the full parity's stamp, and stampHeld what it holds: the
// design's reference, its checker, the palette and the parity's matrix (its
// sizes and themes, #3566: a size added with no full run passed as covered),
// each by its digest.
const stampFile = "site/test/reference/parity.stamp"

func stampHeld() []string {
	return []string{"site/test/reference/view.html", "site/test/reference/harness.html", "site/src/styles/palette.css", "e2e/parity/matrix.json"}
}

// digest is the sha256 of the file at p, in hex.
func digest(p string) (string, error) {
	b, err := readFile(p)
	if err != nil {
		return "", err
	}
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:]), nil
}

// stamped is the digest the stamp's text holds for path f, or "".
func stamped(text, f string) string {
	for l := range strings.SplitSeq(text, "\n") {
		if sum, ok := strings.CutSuffix(l, "  "+f); ok {
			return sum
		}
	}
	return ""
}

// stampCheck is 1 when the reference, the checker, the palette or the matrix
// under root differs from what the last full parity pass stamped: task
// verify's parity stamp.
func stampCheck(root string, o *lines) int {
	b, err := readFile(filepath.Join(root, stampFile))
	if err != nil {
		o.f("parity-stamp: no %s: run the full parity (task parity) and commit the stamp\n", stampFile)
		return 1
	}
	bad := 0
	for _, f := range stampHeld() {
		if got, err := digest(filepath.Join(root, f)); err != nil || got != stamped(string(b), f) {
			o.f("parity-stamp: %s changed since the last full parity pass: run task parity (0 differences) before merge\n", f)
			bad = 1
		}
	}
	if bad == 0 {
		commit := ""
		for l := range strings.SplitSeq(string(b), "\n") {
			if strings.HasPrefix(l, "commit ") {
				commit = l
			}
		}
		o.f("parity-stamp: the reference, its checker, the palette and the matrix are those the last full parity passed (%s)\n", commit)
	}
	return bad
}

// pageDigest is the sha256 of every file of the built page under dir, read in
// the order of their paths.
func pageDigest(dir string) (string, error) {
	var paths []string
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			paths = append(paths, filepath.ToSlash(p))
		}
		return err
	})
	if err != nil {
		return "", err
	}
	slices.Sort(paths)
	h := sha256.New()
	for _, p := range paths {
		b, err := readFile(p)
		if err != nil {
			return "", err
		}
		h.Write(b)
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// stampWrite writes the stamp after a full parity pass of n comparisons at
// commit, which the caller read from git; one that already names this
// reference, checker, palette and matrix is left as it is.
func stampWrite(root, n, commit string, o, e *lines) int {
	path := filepath.Join(root, stampFile)
	old, _ := readFile(path) //nolint:errcheck // no stamp yet is a stamp that names nothing
	var b strings.Builder
	b.WriteString("# The full parity passed with 0 differences. Written by gate parity-stamp; do not edit.\n")
	same := true
	for _, f := range stampHeld() {
		sum, err := digest(filepath.Join(root, f))
		if err != nil {
			e.f("parity-stamp: %v\n", err)
			return 1
		}
		same = same && stamped(string(old), f) == sum
		b.WriteString(sum + "  " + f + "\n")
	}
	if same {
		o.f("parity-stamp: %s already names this reference, checker, palette and matrix; left as it is\n", stampFile)
		return 0
	}
	page, err := pageDigest(filepath.Join(root, "internal", "surfaces", "view", "web", "dist"))
	if err != nil {
		e.f("parity-stamp: %v\n", err)
		return 1
	}
	b.WriteString("page " + page + "\ncomparisons " + n + "\ncommit " + commit + "\n")
	if err := os.WriteFile(path, []byte(b.String()), 0o644); err != nil { //nolint:gosec // a tracked file of the clone's, read by everyone
		e.f("parity-stamp: %v\n", err)
		return 1
	}
	o.f("parity-stamp: %s written; commit it with the change\n", stampFile)
	return 0
}

// browsers is 1, naming the line that installs them, when a browser of names
// has no folder under home, where Playwright keeps them: a proof never
// installs one in its middle (X-196).
func browsers(home string, names []string, e *lines) int {
	var missing []string
	for _, n := range names {
		d := n
		if n == "chromium" {
			d = "chromium_headless_shell"
		}
		if got, err := filepath.Glob(filepath.Join(home, d+"-*")); err != nil || len(got) == 0 {
			missing = append(missing, n)
		}
	}
	if len(missing) == 0 {
		return 0
	}
	e.f("browsers: Playwright's %s not installed under %s: run (cd e2e && npx playwright install --only-shell %s)\n",
		strings.Join(missing, ", "), home, strings.Join(names, " "))
	return 1
}

// A licenceFile is a line of go-licenses' .files report: a module's licence
// file and the module's name.
type licenceFile struct{ path, name string }

// reports appends to b each target's report in dir, keeping each module's
// block once, as the Makefile's awk did over the reports joined: whether a
// line is kept carries from one report into the next, so the lines before a
// report's first module go with the last module before them. It is every
// target's .files lines.
func reports(b *bytes.Buffer, dir string, targets []string) ([]licenceFile, error) {
	seen := map[string]bool{}
	keep := false
	var files []licenceFile
	for _, t := range targets {
		base := filepath.Join(dir, "licences-"+strings.ReplaceAll(t, "/", "-"))
		report, err := readFile(base)
		if err != nil {
			return nil, err
		}
		for l := range strings.Lines(string(report)) {
			if h := strings.TrimSuffix(l, "\n"); strings.HasPrefix(h, "== ") {
				keep = !seen[h]
				seen[h] = true
			}
			if keep {
				b.WriteString(l)
			}
		}
		list, err := readFile(base + ".files")
		if err != nil {
			return nil, err
		}
		for l := range strings.SplitSeq(string(list), "\n") {
			if path, name, ok := strings.Cut(l, "|"); ok && path != "" {
				files = append(files, licenceFile{path, name})
			}
		}
	}
	return files, nil
}

// beside appends to b every notice or licence file in the folder of each of
// files but the licence itself, each module once, in the order of its path,
// as the Makefile's sort -u and its loop did.
func beside(b *bytes.Buffer, files []licenceFile) error {
	slices.SortStableFunc(files, func(x, y licenceFile) int { return strings.Compare(x.path, y.path) })
	files = slices.CompactFunc(files, func(x, y licenceFile) bool { return x.path == y.path })
	for _, f := range files {
		for _, pat := range []string{"NOTICE*", "LICENSE*", "LICENCE*", "COPYING*"} {
			got, _ := filepath.Glob(filepath.Join(filepath.Dir(f.path), pat)) //nolint:errcheck // the patterns are fixed and well formed
			for _, g := range got {
				if st, err := os.Stat(g); err != nil || !st.Mode().IsRegular() || g == f.path {
					continue
				}
				text, err := readFile(g)
				if err != nil {
					return err
				}
				b.WriteString("\n== " + f.name + " (also " + filepath.Base(g) + ")\n\n")
				b.Write(text)
			}
		}
	}
	return nil
}

// notices writes THIRD_PARTY_NOTICES at out from go-licenses' reports in dir,
// licences-<os>-<arch> and its .files for each target: each module's licence
// once, then every other notice or licence file beside it, as the Makefile's
// licences did with awk and sort, then each file of after as it is: the
// licences no module shows, as DuckDB's library holds.
func notices(dir string, targets, after []string, out string, o, e *lines) int {
	var b bytes.Buffer
	b.WriteString("The modules skein and skein-engine link on " + strings.Join(targets, " ") + ", each with its licence, as go-licenses read them at the release.\n")
	b.WriteString("skein's own licence is LICENSE, and its notice NOTICE.\n\n")
	files, err := reports(&b, dir, targets)
	if err == nil {
		err = beside(&b, files)
	}
	counted := b.String()
	for _, f := range after {
		if err != nil {
			break
		}
		var text []byte
		if text, err = readFile(f); err == nil {
			b.WriteString("\n")
			b.Write(text)
		}
	}
	if err == nil {
		err = os.WriteFile(out, b.Bytes(), 0o644) //nolint:gosec // a file every archive carries
	}
	if err != nil {
		e.f("notices: %v\n", err)
		return 1
	}
	modules, more := 0, 0
	for l := range strings.SplitSeq(counted, "\n") {
		switch {
		case !strings.HasPrefix(l, "== "):
		case strings.Contains(l, "(also "):
			more++
		default:
			modules++
		}
	}
	o.f("licences: every module on the list on %s; %s holds %d modules' licences and %d more notice and licence files, then %d files as they are\n",
		strings.Join(targets, " "), out, modules, more, len(after))
	return 0
}

// toolmod makes a module of its own for tools/<name>.mod, in skein's state
// folder outside every clone: a go.mod naming the tools' module, the modfile
// and its .sum beside it. It prints the folder, where go mod tidy -diff reads
// the modfile as make lint-install did, unswayed by skein's own go.mod.
func toolmod(mod string, o, e *lines) int {
	state, err := stateFolder()
	name := strings.TrimSuffix(filepath.Base(mod), ".mod")
	dir := ""
	if err == nil {
		dir = filepath.Join(state, "gate", "toolmod", name)
		err = os.RemoveAll(dir)
	}
	if err == nil {
		err = os.MkdirAll(dir, 0o700)
	}
	if err == nil {
		err = os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module github.com/birdtable/skein/tools\n"), 0o600)
	}
	for _, ext := range []string{".mod", ".sum"} {
		if err != nil {
			break
		}
		var b []byte
		b, err = readFile(strings.TrimSuffix(mod, ".mod") + ext)
		if ext == ".sum" && os.IsNotExist(err) {
			err = nil
			continue
		}
		if err == nil {
			err = os.WriteFile(filepath.Join(dir, name+ext), b, 0o600) //nolint:gosec // skein's state folder, under a tools modfile's name
		}
	}
	if err != nil {
		e.f("gate toolmod: %v\n", err)
		return 1
	}
	o.f("%s\n", dir)
	return 0
}

// nodeMin is the Node the page and the journeys need (site/scripts/ts-resolve.mjs,
// e2e/package.json).
const nodeMin = 24

// nodeOK is whether have, what node --version printed ("" for no node), is
// nodeMin or newer; if not, it says so in one line, the Node found and the one
// needed, before any npm runs (X-175).
func nodeOK(have string, e *lines) int {
	v := strings.TrimPrefix(strings.TrimSpace(have), "v")
	major, _, _ := strings.Cut(v, ".")
	if n, err := strconv.Atoi(major); err == nil && n >= nodeMin {
		return 0
	}
	if v == "" {
		v = "not found"
	}
	e.f("web-install: Node %s is on PATH, Node %d or newer is needed: put a newer Node first on PATH (AGENTS.md)\n", v, nodeMin)
	return 1
}

// parityPass notes that the full parity passed on tree, under common, git's
// common dir (#3842): its workers, its seconds and the time. The note is a
// convenience of the clone, no proof line: skein proven never reads it.
func parityPass(common, tree, workers, seconds string, e *lines) int {
	dir := filepath.Join(common, "skein-parity")
	err := os.MkdirAll(dir, 0o700) //nolint:gosec // G703: git's common dir and a tree hash, from the Taskfile
	if err == nil {
		note := "tree=" + tree + " workers=" + workers + " seconds=" + seconds + " at=" + time.Now().UTC().Format(time.RFC3339) + "\n"
		err = os.WriteFile(filepath.Join(dir, tree), []byte(note), 0o600) //nolint:gosec // G703: as above
	}
	if err != nil {
		e.f("gate parity-pass: %v\n", err)
		return 1
	}
	return 0
}

// parityPassed prints tree's note and is 0 only when it reads as that tree's:
// none, an unreadable one or another tree's is 1, so the parity runs (R9).
func parityPassed(common, tree string, o *lines) int {
	b, err := readFile(filepath.Join(common, "skein-parity", tree))
	f := strings.Fields(string(b))
	if err != nil || len(f) != 4 || f[0] != "tree="+tree || !strings.HasPrefix(f[1], "workers=") ||
		!strings.HasPrefix(f[2], "seconds=") || !strings.HasPrefix(f[3], "at=") {
		return 1
	}
	o.f("%s\n", strings.Join(f, " "))
	return 0
}
