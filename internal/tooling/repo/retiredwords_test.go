package repo

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/names"
)

// wordsFile holds the list, so it is the one file that may spell the words.
const wordsFile = "internal/kernel/names/words.go"

// refusedWord matches one of names.Words that people no longer read: in any
// case, plural or not, and across a wrapped line.
func refusedWord() *regexp.Regexp {
	var alts []string
	for _, w := range names.Words() {
		if w.Status == names.Keep {
			continue
		}
		parts := strings.Fields(w.Text)
		for i, p := range parts {
			parts[i] = regexp.QuoteMeta(p)
		}
		alts = append(alts, strings.Join(parts, `[\s-]+`))
	}
	return regexp.MustCompile(`(?i)\b(?:` + strings.Join(alts, "|") + `)s?\b`)
}

// readWhole is a file a person reads as it is. The changelog, the register
// and the run logs are history, and keep the words of their day.
func readWhole(p string) bool {
	switch {
	case p == "CHANGELOG.md", strings.HasPrefix(p, "docs/register/"), strings.HasPrefix(p, "docs/runs/"):
		return false
	case strings.HasPrefix(p, ".changes/"):
		return strings.HasPrefix(p, ".changes/unreleased/")
	case strings.HasPrefix(p, "internal/kernel/starter/starters/"):
		return true
	}
	return path.Ext(p) == ".md"
}

// shipsStrings is a Go file whose strings a person can meet: the program's
// own, the skills it writes among them.
func shipsStrings(p string) bool {
	inProgram := strings.HasPrefix(p, "cmd/") || strings.HasPrefix(p, "internal/")
	return inProgram && path.Ext(p) == ".go" && !strings.HasSuffix(p, "_test.go") &&
		!strings.HasPrefix(p, "internal/tooling/") && !slices.Contains(strings.Split(p, "/"), "testdata") &&
		p != wordsFile
}

// No retired word is in the docs, the change notes, the starter files or a
// string of the program. names.Words is the list.
//
// What it costs when this fails: a person reads a word skein stopped using
// and looks for a part of it that is not there.
func TestNoRetiredWordInWhatPeopleRead(t *testing.T) {
	t.Parallel()
	tree, err := treeOnce()
	if err != nil {
		t.Fatal(err)
	}
	refused, fset := refusedWord(), token.NewFileSet()
	docs, literals := 0, 0
	for p, f := range tree {
		switch {
		case readWhole(p):
			docs++
			text := string(f.Data)
			for _, at := range refused.FindAllStringIndex(text, -1) {
				t.Errorf("%s:%d: %q is a retired word (%s)", p, 1+strings.Count(text[:at[0]], "\n"), text[at[0]:at[1]], wordsFile)
			}
		case shipsStrings(p):
			file, err := parser.ParseFile(fset, p, f.Data, parser.SkipObjectResolution)
			if err != nil {
				t.Fatal(err)
			}
			ast.Inspect(file, func(n ast.Node) bool {
				lit, ok := n.(*ast.BasicLit)
				if !ok || lit.Kind != token.STRING {
					return true
				}
				literals++
				if s, err := strconv.Unquote(lit.Value); err == nil && refused.MatchString(s) {
					t.Errorf("%s: %q is a retired word (%s)", fset.Position(lit.Pos()), refused.FindString(s), wordsFile)
				}
				return true
			})
		}
	}
	if docs < 20 || literals < 1000 {
		t.Fatalf("read %d documents and %d strings, too few to be the repository's", docs, literals)
	}
}

// The matcher finds a retired word however it is cased, counted or wrapped,
// and leaves a longer word alone.
func TestARetiredWordIsFound(t *testing.T) {
	t.Parallel()
	refused := refusedWord()
	for _, s := range []string{"the Controller", "two controllers", "in runner\nmode", "a desktop-server"} {
		if !refused.MatchString(s) {
			t.Errorf("%q passes", s)
		}
	}
	for _, s := range []string{"a controllership", "the runner", "hosted runners"} {
		if refused.MatchString(s) {
			t.Errorf("%q is refused", s)
		}
	}
}
