package repo

// CHANGELOG.md against changie's files and against itself, as the owner's other tools hold
// theirs, without the API number skein has no use for.

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// changie merge writes CHANGELOG.md from .changes (#3457): the header, then each version's
// file, newest first, a blank line between. The past versions are files of their own, word for
// word as CHANGELOG.md held them, so the merge at the next release rewrites nothing of them.
//
// What it costs when this fails: the next release's changie merge rewrites a past entry, or
// drops one a person wrote into CHANGELOG.md by hand and not into .changes.
func TestTheChangelogIsChangiesMergeOfItsFiles(t *testing.T) {
	t.Parallel()
	root := filepath.Join("..", "..", "..")
	read := func(rel string) string {
		t.Helper()
		b, err := os.ReadFile(filepath.Join(root, rel))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	files, _ := filepath.Glob(filepath.Join(root, ".changes", "v*.md"))
	if len(files) == 0 {
		t.Fatal("no version under .changes, so this checked nothing")
	}
	type version struct {
		v    [3]int
		text string
	}
	var vs []version
	for _, f := range files {
		m := regexp.MustCompile(`^v(\d+)\.(\d+)\.(\d+)\.md$`).FindStringSubmatch(filepath.Base(f))
		if m == nil {
			t.Errorf("%s is not vMAJOR.MINOR.PATCH.md", f)
			continue
		}
		var v [3]int
		for i := range 3 {
			v[i], _ = strconv.Atoi(m[i+1])
		}
		vs = append(vs, version{v, read(filepath.Join(".changes", filepath.Base(f)))})
	}
	slices.SortFunc(vs, func(a, b version) int {
		if older(a.v, b.v) {
			return 1
		}
		return -1
	})
	parts := []string{read(".changes/header.tpl.md")}
	for _, v := range vs {
		parts = append(parts, v.text)
	}
	if want := strings.Join(parts, "\n"); read("CHANGELOG.md") != want {
		t.Error("CHANGELOG.md is not .changes/header.tpl.md and each .changes/vX.Y.Z.md, newest first, a blank line between: write the entry in .changes and run changie merge")
	}
}

// An entry is plain words a person writes (#3457): each change file under .changes/unreleased
// holds a body, and none is a commit subject in the conventional form (fix:, feat(x):), which is
// what a changelog drafted from the commit log looks like.
//
// What it costs when this fails: a release's notes are the commit log, not what a person
// running skein would notice.
func TestEveryChangeFileIsPlainWords(t *testing.T) {
	t.Parallel()
	files, _ := filepath.Glob(filepath.Join("..", "..", "..", ".changes", "unreleased", "*.yaml"))
	conventional := regexp.MustCompile(`(?m)^['"]?(- )?(feat|fix|chore|refactor|docs|ci|test|build|perf|style)(\([^)]*\))?!?: `)
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		body := regexp.MustCompile(`(?ms)^body: ?(.*?)^time:`).FindSubmatch(b)
		switch {
		case body == nil || strings.Trim(string(body[1]), " |>'\"\n") == "":
			t.Errorf("%s has no body: write what a person running skein would notice", filepath.Base(f))
		case conventional.Match(body[1]):
			t.Errorf("%s reads as a commit subject (%s): write it in plain words", filepath.Base(f), conventional.Find(body[1]))
		}
	}
}

// Each entry is a release, ## vMAJOR.MINOR.PATCH (the date), newest first.
// Before the first release there are none, and the header is all there is.
//
// What it costs when this fails: an entry is out of order and a release
// looks older than it is, or a heading make release cannot find (it greps
// for "## vX.Y.Z ") makes it draft the same entry again.
func TestEveryChangelogEntryIsAReleaseNewestFirst(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", "..", "CHANGELOG.md"))
	if err != nil {
		t.Fatal(err)
	}
	heading := regexp.MustCompile(`^## v(\d+)\.(\d+)\.(\d+) \(\d{1,2} [A-Z][a-z]+ \d{4}\)$`)
	var entries [][3]int
	var names []string
	for _, line := range strings.Split(string(b), "\n") {
		if !strings.HasPrefix(line, "## ") {
			continue
		}
		m := heading.FindStringSubmatch(line)
		if m == nil {
			t.Errorf("CHANGELOG.md: %q is not ## vMAJOR.MINOR.PATCH (14 October 2026)", line)
			continue
		}
		var v [3]int
		for i := range 3 {
			v[i], _ = strconv.Atoi(m[i+1])
		}
		if n := len(entries); n > 0 && !older(v, entries[n-1]) {
			t.Errorf("CHANGELOG.md: %s is below %s and not older than it", line, names[n-1])
		}
		entries, names = append(entries, v), append(names, line)
	}
}

func older(a, b [3]int) bool {
	for i := range 3 {
		if a[i] != b[i] {
			return a[i] < b[i]
		}
	}
	return false
}

// The heading rule above, against headings it must refuse and pass.
func TestTheChangelogHeadingRuleRefusesADraftHeading(t *testing.T) {
	heading := regexp.MustCompile(`^## v(\d+)\.(\d+)\.(\d+) \(\d{1,2} [A-Z][a-z]+ \d{4}\)$`)
	for _, c := range []struct {
		line string
		ok   bool
	}{
		{"## v0.1.0 (20 October 2026)", true},
		{"## v1.12.3 (1 May 2027)", true},
		{"## Unreleased", false},
		{"## 0.1.0 (20 October 2026)", false},
		{"## v0.1.0", false},
	} {
		if got := heading.MatchString(c.line); got != c.ok {
			t.Errorf("%q: matched %v, want %v", c.line, got, c.ok)
		}
	}
	if !older([3]int{0, 1, 9}, [3]int{0, 2, 0}) || older([3]int{0, 2, 0}, [3]int{0, 2, 0}) {
		t.Error("older does not order versions")
	}
}
