package repo

import (
	"bytes"
	"fmt"
	"os"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// shippedText is whether the file is one the tree ships as text: a markdown
// file, a workflow or a yaml file, outside any testdata folder.
func shippedText(p string) bool {
	if slices.Contains(strings.Split(p, "/"), "testdata") {
		return false
	}
	switch path.Ext(p) {
	case ".md", ".yaml", ".yml":
		return true
	}
	return strings.HasPrefix(p, ".github/workflows/")
}

func TestNoPrivateTextInTheShippedTree(t *testing.T) {
	t.Parallel()
	// privateText are the shapes of text the shipped tree must not carry: a
	// tracker id, a link to a pull request below the public history, a design-log
	// id, and an attribution or quote from the people who ran the project. A hit
	// is reported as its file and line, never its text.
	privateText := []struct {
		what string
		re   *regexp.Regexp
	}{
		{"a private id of four digits or more", regexp.MustCompile(`#\d{4,}`)},
		{"a design-log id", regexp.MustCompile(`\bD(12|13|15|19|20|22|28|30)\b|[Dd]ecision \d+`)},
		{"a seat or role as the actor of a dated decision", regexp.MustCompile(`(?i)\b(operator|hub|e2e|steward|designer|gragas)\b[^\n]{0,12}\b\d{1,2} (Jan|Feb|Mar|Apr|May|Jun|Jul|Aug|Sep|Oct|Nov|Dec)\b`)},
		{"a quote from the operator", regexp.MustCompile(`(?i)\boperator\b[^\n]{0,30}[:,]\s*["“']`)},
	}

	// A link to skein's own pull request or issue resolves publicly only for the
	// pull requests made after the history went public.
	privateLink := regexp.MustCompile(`birdtable/skein/(?:pull|issues)/(\d+)`)

	const firstPublicPull = 403

	tree := repoTree(t)
	var hits []string
	for _, p := range filesIn(t, shippedText) {
		for i, line := range strings.Split(string(tree[p].Data), "\n") {
			if p == "CHANGELOG.md" && strings.HasPrefix(line, "## ") {
				continue
			}
			for _, r := range privateText {
				if r.re.MatchString(line) {
					hits = append(hits, fmt.Sprintf("%s:%d: %s", p, i+1, r.what))
				}
			}
			for _, m := range privateLink.FindAllStringSubmatch(line, -1) {
				switch n, _ := strconv.Atoi(m[1]); {
				case strings.HasPrefix(p, "docs/register/"):
					hits = append(hits, fmt.Sprintf("%s:%d: a pull request or issue link (a register row links its commit alone)", p, i+1))
				case n < firstPublicPull:
					hits = append(hits, fmt.Sprintf("%s:%d: a link below the public history", p, i+1))
				}
			}
		}
	}
	if len(hits) > 0 {
		t.Errorf("%d lines carry text private to the project (the file and line, not the text):\n  %s", len(hits), strings.Join(hits, "\n  "))
	}
}

// privateIDHeld lists the files that still carry a tracker id because an open
// pull request touches them. The list only shrinks: a file that is clean comes
// off it, and a file not on it that carries an id is red.
const privateIDHeld = "testdata/private-ids-held.txt"

// anyText is whether the file is text the tree ships: anything tracked but a
// picture, a vector drawing or a file a test reads as its fixture.
func anyText(p string, data []byte) bool {
	if slices.Contains(strings.Split(p, "/"), "testdata") || strings.HasPrefix(p, "docs/images/") {
		return false
	}
	switch path.Ext(p) {
	case ".svg", ".png", ".jpg", ".gif", ".ico", ".woff", ".woff2":
		return false
	}
	return !bytes.Contains(data, []byte{0})
}

// A hex colour is six or eight digits after the hash, and a tracker id four or
// five, so the digits end at the id: a hash and four digits is one, and a hash and six is not. A word
// character or a slash before the hash is another project's reference.
var privateID = regexp.MustCompile(`(^|[^\w/.&-])#\d{4,5}\b`)

func TestNoTrackerIDInAnyTextFile(t *testing.T) {
	t.Parallel()
	held := map[string]bool{}
	list, err := os.ReadFile(privateIDHeld)
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range strings.Split(string(list), "\n") {
		if l = strings.TrimSpace(l); l != "" && !strings.HasPrefix(l, "#") {
			held[l] = true
		}
	}
	tree := repoTree(t)
	found := map[string][]int{}
	for p, f := range tree {
		if !anyText(p, f.Data) {
			continue
		}
		for i, line := range strings.Split(string(f.Data), "\n") {
			if privateID.MatchString(line) {
				found[p] = append(found[p], i+1)
			}
		}
	}
	var hits []string
	for p, lines := range found {
		if !held[p] {
			hits = append(hits, fmt.Sprintf("%s: lines %v", p, lines))
		}
	}
	for p := range held {
		if _, ok := found[p]; !ok {
			hits = append(hits, p+": on "+privateIDHeld+" and clean, so take it off")
		}
	}
	slices.Sort(hits)
	if len(hits) > 0 {
		t.Errorf("%d files and the held list disagree (the file and lines, not the text):\n  %s", len(hits), strings.Join(hits, "\n  "))
	}
}
