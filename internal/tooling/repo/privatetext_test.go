package repo

import (
	"fmt"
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
