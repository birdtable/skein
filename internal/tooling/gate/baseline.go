package main

// One Linux baseline per tree: a proof's go tier keeps each package's and each
// test's result in <dir>/<tree>.json (gate go --results <dir> --tree <tree>), the next drain
// compares its own results with the file for main's tree (gate compare), and a seat runs a
// baseline only when main's tree has none (gate baseline). Where <dir> is, and who runs what, is
// e2e's: the file says nothing of the machine it ran on.

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/birdtable/go-files/appdirs"
)

// The results' statuses: go test -json's own words for a test or package that ended.
const (
	statusPass = "pass"
	statusFail = "fail"
	statusSkip = "skip"
	// actionOutput is the event that carries a line a test or a package wrote.
	actionOutput = "output"
)

// Results is what one go tier ended with, by package below the module, then by test (a
// subtest by its whole name). A flake retried green is pass: the tier's verdict, not its first
// run's. Format 2 also keeps each failed test's failure text, as a digest of the text with what
// changes from run to run taken out (failText), so a test red on base and on head with another
// failure is the head's. Format 1, the name alone, is still read, and compared by name.
type Results struct {
	Format   int                   `json:"format"`
	Tree     string                `json:"tree"`
	Packages map[string]*pkgResult `json:"packages"`

	out map[string]*strings.Builder // each test's own output while the run is read, by package and test
}

type pkgResult struct {
	Status string            `json:"status,omitempty"`
	Tests  map[string]string `json:"tests,omitempty"`
	Fails  map[string]string `json:"fails,omitempty"` // a failed test's failText digest, format 2
}

// The formats a results file is written in and read in.
const (
	formatByName = 1
	formatByText = 2
)

// treeHash is a tree's whole hash, SHA-1's or SHA-256's: a file is named for one, never for a prefix.
var treeHash = regexp.MustCompile(`^(?:[0-9a-f]{40}|[0-9a-f]{64})$`)

func newResults() Results {
	return Results{Format: formatByText, Packages: map[string]*pkgResult{}, out: map[string]*strings.Builder{}}
}

func (rs Results) pkg(p string) *pkgResult {
	p = folder(p)
	if rs.Packages[p] == nil {
		rs.Packages[p] = &pkgResult{Tests: map[string]string{}}
	}
	return rs.Packages[p]
}

// note keeps an event that ends a test or a package, and a test's output until it ends: a
// failed test keeps its failure text's digest.
func (rs Results) note(ev testEvent) {
	key := folder(ev.Package) + " " + ev.Test
	if ev.Action == actionOutput && ev.Test != "" && rs.out != nil {
		if rs.out[key] == nil {
			rs.out[key] = &strings.Builder{}
		}
		_, _ = rs.out[key].WriteString(ev.Output) // a Builder's write never fails
		return
	}
	if ev.Action != statusPass && ev.Action != statusFail && ev.Action != statusSkip {
		return
	}
	if ev.Test == "" {
		rs.pkg(ev.Package).Status = ev.Action
		return
	}
	p := rs.pkg(ev.Package)
	p.Tests[ev.Test] = ev.Action
	if ev.Action == statusFail {
		if p.Fails == nil {
			p.Fails = map[string]string{}
		}
		text := ""
		if b := rs.out[key]; b != nil {
			text = b.String()
		}
		p.Fails[ev.Test] = failDigest(text, os.TempDir(), cloneRoot())
	}
	delete(rs.out, key)
}

// What changes from one run of the same failure to the next: a temporary folder, a duration, a
// pid, an address, a line number in a file the trees may have moved, and the version a build no
// tag reaches (v0.0.0-<commit>). Each is replaced by a word.
var (
	failWord  = regexp.MustCompile(`[^\s'"]+`)
	failStamp = regexp.MustCompile(`\bv0\.0\.0-[0-9a-f]{7,40}\b`)
	failDur   = regexp.MustCompile(`\b(?:\d+(?:\.\d+)?(?:ns|µs|us|ms|s|m|h))+\b`)
	failPid   = regexp.MustCompile(`(?i)\bpid[ =:]*\d+`)
	failAddr  = regexp.MustCompile(`\b0x[0-9a-fA-F]+\b`)
	failLine  = regexp.MustCompile(`(\.go):\d+(?::\d+)?`)
	failGo    = regexp.MustCompile(`^\s*(?:=== (?:RUN|PAUSE|CONT|NAME)|--- (?:FAIL|PASS|SKIP):)`)
)

// hideTemps is w, a word of the text, with each path in it below one of this system's temporary
// folders replaced by a word: alone, at the end of a longer word (--dir=<path>), and up to a colon
// (<path>:40:). Where a path begins is go-files' to say, a drive's letter included.
func hideTemps(w string, temps appdirs.Roots) string {
	for i := range w {
		if !temps.Holds(w[i:]) {
			continue
		}
		below := i + strings.IndexAny(w[i:], `/\`)
		end := strings.IndexByte(w[below:], ':')
		if end < 0 {
			return w[:i] + "<tmp>"
		}
		return w[:i] + "<tmp>" + hideTemps(w[below+end:], temps)
	}
	return w
}

// failTmpDir matches a path under the run's own temporary folder, tmp (its TMPDIR), as given and
// with its links resolved: a seat whose TMPDIR is not under /tmp or /var/folders writes every
// t.TempDir there. Nil when tmp is empty or the root.
func failTmpDir(tmp string) *regexp.Regexp {
	var alts []string
	for _, d := range []string{tmp, evalSymlinks(tmp)} {
		d = strings.TrimRight(d, "/")
		if d == "" || slices.Contains(alts, regexp.QuoteMeta(d)) {
			continue
		}
		alts = append(alts, regexp.QuoteMeta(d))
	}
	if len(alts) == 0 {
		return nil
	}
	return regexp.MustCompile(`(?:` + strings.Join(alts, "|") + `)(?:[/` + regexp.QuoteMeta(string(filepath.Separator)) + `][^\s:'"]*)?`)
}

// evalSymlinks is the path with its links resolved, or "" when it can't be.
func evalSymlinks(p string) string {
	if p == "" {
		return ""
	}
	r, err := filepath.EvalSymlinks(p)
	if err != nil {
		return ""
	}
	return r
}

// failText is a test's own output as the same failure says it on every run: go test's own
// lines (=== RUN, --- FAIL) left out, and a temporary path (under tmp, the run's own temporary
// folder, or a system one), the clone's root, a duration, a pid, an address, a line number and
// an untagged build's version each replaced by a word.
func failText(out, tmp, root string) string {
	tmpDir, rootDir, temps := failTmpDir(tmp), failRoot(root), appdirs.TempRoots()
	var b strings.Builder
	for l := range strings.Lines(out) {
		if failGo.MatchString(l) {
			continue
		}
		if tmpDir != nil {
			l = tmpDir.ReplaceAllString(l, "<tmp>")
		}
		l = rootDir.Replace(l)
		l = failWord.ReplaceAllStringFunc(l, func(w string) string { return hideTemps(w, temps) })
		l = failStamp.ReplaceAllString(l, "v0.0.0-<sha>")
		l = failAddr.ReplaceAllString(l, "<addr>")
		l = failPid.ReplaceAllString(l, "pid <n>")
		l = failDur.ReplaceAllString(l, "<dur>")
		l = failLine.ReplaceAllString(l, "$1")
		_, _ = b.WriteString(l) // a Builder's write never fails
	}
	return b.String()
}

// failDigest is failText's digest: the file keeps a failure's identity, not its text.
func failDigest(out, tmp, root string) string {
	sum := sha256.Sum256([]byte(failText(out, tmp, root)))
	return hex.EncodeToString(sum[:8])
}

// failRoot replaces the clone's root, as given and with its links resolved, by <repo> where a
// path goes on below it: a panic's trace names each file by its absolute path, which differs
// from one clone to the next, while the path below the root is the failure's own.
func failRoot(root string) *strings.Replacer {
	var pairs []string
	for _, d := range []string{root, evalSymlinks(root)} {
		d = strings.TrimRight(d, "/")
		if d == "" || slices.Contains(pairs, d+"/") {
			continue
		}
		pairs = append(pairs, d+"/", "<repo>/")
	}
	return strings.NewReplacer(pairs...)
}

// cloneRoot is the folder holding the module's go.mod at or above the working folder, which the
// tier runs in, or "" when there is none or it can't be read.
func cloneRoot() string {
	d, err := os.Getwd()
	if err != nil {
		return ""
	}
	for {
		if _, err := os.Stat(filepath.Join(d, "go.mod")); err == nil {
			return d
		}
		up := filepath.Dir(d)
		if up == d {
			return ""
		}
		d = up
	}
}

// retriedGreen marks a test the flakes list retried green: it and its subtests pass, and its
// package passes when nothing else in it failed.
func (rs Results) retriedGreen(r red) {
	p := rs.pkg(r.pkg)
	for name, st := range p.Tests {
		if st == statusFail && (name == r.test || strings.HasPrefix(name, r.test+"/")) {
			p.Tests[name] = statusPass
			delete(p.Fails, name)
		}
	}
	if p.Status == statusFail && !slices.Contains(slices.Collect(maps.Values(p.Tests)), statusFail) {
		p.Status = statusPass
	}
}

// writeResults writes rs as <dir>/<tree>.json whole: a reader finds the old file or the new one.
func writeResults(dir string, rs Results) (string, error) {
	if err := os.MkdirAll(dir, 0o750); err != nil { //nolint:gosec // the results folder the proof names
		return "", err
	}
	b, err := json.MarshalIndent(rs, "", "  ")
	if err != nil {
		return "", err
	}
	f, err := os.CreateTemp(dir, ".results-*")
	if err != nil {
		return "", err
	}
	_, err = f.Write(append(b, '\n'))
	err = errors.Join(err, f.Close())
	path := filepath.Join(dir, rs.Tree+".json")
	if err == nil {
		err = os.Rename(f.Name(), path) //nolint:gosec // into the folder the proof names, as a whole tree hash
	}
	if err != nil {
		_ = os.Remove(f.Name()) //nolint:errcheck,gosec // the temporary file it made; the write's error is the one told
		return "", err
	}
	return path, nil
}

// readResults reads a results file, refusing one that is not whole.
func readResults(path string) (Results, error) {
	b, err := os.ReadFile(path) //nolint:gosec // a results file the proof names
	if err != nil {
		return Results{}, err
	}
	var rs Results
	if err := json.Unmarshal(b, &rs); err != nil {
		return Results{}, err
	}
	if (rs.Format != formatByName && rs.Format != formatByText) || !treeHash.MatchString(rs.Tree) || rs.Packages == nil {
		return Results{}, errors.New("not a results file: format 1 or 2, a whole tree hash and its packages")
	}
	return rs, nil
}

// baseline says whether tree has its results in dir: 0 with the file's path, 1 when it has none
// (the seat runs a baseline), 2 when the file is there and cannot be read, or names another tree.
func baseline(tree, dir string, o, e *lines) int {
	if !treeHash.MatchString(tree) {
		e.f("gate baseline: %q is not a whole tree hash\n", tree)
		return 2
	}
	path := filepath.Join(dir, tree+".json")
	rs, err := readResults(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		o.f("no baseline: %s holds no results for tree %s\n", dir, tree)
		return 1
	case err != nil:
		e.f("gate baseline: %s: %v\n", path, err)
		return 2
	case rs.Tree != tree:
		e.f("gate baseline: %s names tree %s\n", path, rs.Tree)
		return 2
	}
	o.f("%s\n", path)
	return 0
}

// compare prints each test red on head and not red on base (green, skipped or not there: a new
// test red is the head's own), each test red on both with another failure text (both files
// format 2), and each package red on head with no test red in it that base did not fail. A
// format 1 file holds no failure text, so the compare is by name, and says so first. 0 when
// there is none, 1 when there is, 2 when a file cannot be read.
func compare(basePath, headPath string, o, e *lines) int {
	base, err := readResults(basePath)
	if err != nil {
		e.f("gate compare: %s: %v\n", basePath, err)
		return 2
	}
	head, err := readResults(headPath)
	if err != nil {
		e.f("gate compare: %s: %v\n", headPath, err)
		return 2
	}
	byText := byFailText(base, head, basePath, headPath, o)
	code := 0
	for _, p := range slices.Sorted(maps.Keys(head.Packages)) {
		hp, bp := head.Packages[p], base.Packages[p]
		if bp == nil {
			bp = &pkgResult{}
		}
		reds := 0
		for _, t := range slices.Sorted(maps.Keys(hp.Tests)) {
			if hp.Tests[t] != statusFail {
				continue
			}
			reds++
			switch {
			case bp.Tests[t] != statusFail:
				o.f("red on head, %s on base: %s %s\n", cmpWord(bp.Tests[t]), p, t)
				code = 1
			case byText && hp.Fails[t] != bp.Fails[t]:
				o.f("red on head, red on base with another failure: %s %s\n", p, t)
				code = 1
			}
		}
		if hp.Status == statusFail && reds == 0 && bp.Status != statusFail {
			o.f("red on head, %s on base: %s, with no test red (a build error, a timeout or an exit)\n", cmpWord(bp.Status), p)
			code = 1
		}
	}
	return code
}

// byFailText says whether both files keep failure texts; when one is format 1 it says the
// compare is by name, naming that file.
func byFailText(base, head Results, basePath, headPath string, o *lines) bool {
	if base.Format >= formatByText && head.Format >= formatByText {
		return true
	}
	named := headPath
	if base.Format < formatByText {
		named = basePath
	}
	o.f("compare by name: %s is format 1, so a test red on both is not compared by its failure text\n", named)
	return false
}

func cmpWord(status string) string {
	if status == "" {
		return "not there"
	}
	return status
}

// differs names each package whose cached and uncached results for one tree are not the same,
// in its own status or a test's: 0 when none, 1 when one is, 2 unreadable.
func differs(cachedPath, freshPath string, o, e *lines) int {
	var got [2]Results
	for i, path := range []string{cachedPath, freshPath} {
		rs, err := readResults(path)
		if err != nil {
			e.f("gate differs: %s: %v\n", path, err)
			return 2
		}
		got[i] = rs
	}
	cached, fresh := got[0].Packages, got[1].Packages
	all := maps.Clone(cached)
	maps.Copy(all, fresh)
	code := 0
	for _, p := range slices.Sorted(maps.Keys(all)) {
		c, f := cached[p], fresh[p]
		if c == nil || f == nil || c.Status != f.Status || !maps.Equal(c.Tests, f.Tests) {
			o.f("differs: %s: cached and uncached results are not the same\n", p)
			code = 1
		}
	}
	return code
}
