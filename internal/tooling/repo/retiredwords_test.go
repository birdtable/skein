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

	"github.com/birdtable/skein/internal/app/renamed"
	"github.com/birdtable/skein/internal/hook"
	"github.com/birdtable/skein/internal/kernel/names"
	"github.com/birdtable/skein/internal/kernel/retired"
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

// readWhole is a file a person reads as it is, a figure among them. The changelog, the register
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
	return path.Ext(p) == ".md" || strings.HasPrefix(p, "docs/") && path.Ext(p) == ".svg"
}

// shipsStrings is a Go file whose strings a person can meet: the program's
// own, the skills it writes among them.
func shipsStrings(p string) bool {
	inProgram := strings.HasPrefix(p, "cmd/") || strings.HasPrefix(p, "internal/")
	return inProgram && path.Ext(p) == ".go" && !strings.HasSuffix(p, "_test.go") &&
		!strings.HasPrefix(p, "internal/tooling/") && !slices.Contains(strings.Split(p, "/"), "testdata") &&
		p != wordsFile
}

// A passage is text a person reads: a whole file, or one string of the
// program, and the line of path it starts on.
type passage struct {
	path string
	line int
	text string
}

// passages is everything people read: the docs, the change notes, the starter
// files and the program's strings.
func passages(t *testing.T) []passage {
	t.Helper()
	tree, err := treeOnce()
	if err != nil {
		t.Fatal(err)
	}
	var out []passage
	fset, docs := token.NewFileSet(), 0
	for p, f := range tree {
		switch {
		case readWhole(p):
			docs++
			out = append(out, passage{p, 1, string(f.Data)})
		case shipsStrings(p):
			file, err := parser.ParseFile(fset, p, f.Data, parser.SkipObjectResolution)
			if err != nil {
				t.Fatal(err)
			}
			ast.Inspect(file, func(n ast.Node) bool {
				if f, ok := n.(*ast.Field); ok && f.Tag != nil {
					return false // a key of --json, which the renames leave
				}
				if lit, ok := n.(*ast.BasicLit); ok && lit.Kind == token.STRING {
					if s, err := strconv.Unquote(lit.Value); err == nil {
						out = append(out, passage{p, fset.Position(lit.Pos()).Line, s})
					}
				}
				return true
			})
		}
	}
	if literals := len(out) - docs; docs < 20 || literals < 1000 {
		t.Fatalf("read %d documents and %d strings, too few to be the repository's", docs, literals)
	}
	return out
}

// No retired word is in the docs, the change notes, the starter files or a
// string of the program. names.Words is the list.
//
// What it costs when this fails: a person reads a word skein stopped using
// and looks for a part of it that is not there.
func TestNoRetiredWordInWhatPeopleRead(t *testing.T) {
	t.Parallel()
	refused := refusedWord()
	for _, p := range passages(t) {
		for _, at := range refused.FindAllStringIndex(p.text, -1) {
			t.Errorf("%s:%d: %q is a retired word (%s)", p.path, p.line+strings.Count(p.text[:at[0]], "\n"), p.text[at[0]:at[1]], wordsFile)
		}
	}
}

// renames is the one section of a doc that types the old names, beside
// today's.
const renames = "## Names 0.6 changed"

// oldNames is each line of p that types a command or a flag kernel/retired
// holds, as "path:line: what to type". A page's own list of the renames is
// left out, and so is a change note's old name beside today's.
func oldNames(p passage) []string {
	as := p.path
	if shipsStrings(p.path) || path.Ext(p.path) == ".svg" {
		as = "" // any text of a string or a figure may be a command
	}
	lines := strings.Split(p.text, "\n")
	from := slices.Index(lines, renames)
	to := len(lines)
	if from >= 0 {
		if n := slices.IndexFunc(lines[from+1:], func(l string) bool { return strings.HasPrefix(l, "## ") }); n >= 0 {
			to = from + 1 + n
		}
	}
	var out []string
	for _, f := range renamed.In(as, []byte(p.text)) {
		if from >= 0 && f.Line > from && f.Line <= to {
			continue
		}
		f.Names = slices.DeleteFunc(f.Names, func(n retired.Name) bool {
			return stillSaid(n) || strings.HasPrefix(p.path, ".changes/") && saysTodays(lines[f.Line-1], n)
		})
		if len(f.Names) > 0 {
			out = append(out, p.path+":"+strconv.Itoa(p.line+f.Line-1)+": "+f.Says())
		}
	}
	return out
}

// stillSaid is whether n is the one old name the program and its docs still
// say: every session of this release carries SKEIN_PROJECT.
func stillSaid(n retired.Name) bool {
	return n.Kind == retired.Env && n.Old == "SKEIN_PROJECT"
}

// saysTodays is whether line types what replaced n, or the line n is refused
// with.
func saysTodays(line string, n retired.Name) bool {
	return n.New != "" && strings.Contains(line, "`"+names.Tool+" "+n.New+"`") || strings.Contains(line, n.Line())
}

// No command or flag that kernel/retired holds is typed in what people read.
//
// What it costs when this fails: a person types the line skein or its docs
// gave them, and is refused by the release it came with.
func TestNoRetiredCommandInWhatPeopleRead(t *testing.T) {
	t.Parallel()
	for _, p := range passages(t) {
		for _, old := range oldNames(p) {
			t.Error(old)
		}
	}
}

// An old name is found in a doc, a figure, a change note and a string of the
// program, and passes where it is said beside today's.
//
// What it costs when this fails: the test above reads everything and refuses
// nothing, or refuses the page that tells a person what changed.
func TestARetiredCommandIsFound(t *testing.T) {
	t.Parallel()
	const note, str = ".changes/unreleased/a.yaml", "internal/cli/cmd/a.go"
	for _, c := range []struct{ path, text, want string }{
		{"docs/a.md", "One\n`skein park hub`\n", "docs/a.md:8: skein park: now skein agent pause"},
		{"docs/a.md", renames + "\n`skein park`\n## Next\n`skein up`\n", "docs/a.md:10: skein up: now skein fleet start"},
		{"docs/a.svg", "<text>skein config show</text>", "docs/a.svg:7: skein config: now skein agent show, or skein kind show of a kind"},
		{str, "run skein stop --all", str + ":7: skein stop --all: now skein fleet stop"},
		{str, "skein agent start hub --project acme", str + ":7: skein --project: now --fleet"},
		{note, "`skein park` waits", note + ":7: skein park: now skein agent pause"},
		{note, "`skein park` is `skein agent pause`", ""},
		{note, "`skein status` is not `skein agent send`", note + ":7: skein status: now skein agent, or skein fleet show for the overview"},
		{str, "`skein park` is `skein agent pause`", str + ":7: skein park: now skein agent pause"},
		{str, "SKEIN_PROJECT", ""},
		{"docs/a.md", "`skein agent pause hub`", ""},
	} {
		if got := strings.Join(oldNames(passage{c.path, 7, c.text}), "|"); got != c.want {
			t.Errorf("%s %q: %q, want %q", c.path, c.text, got, c.want)
		}
	}
	if next := (retired.Name{Kind: retired.Env, Old: "SKEIN_FILE", New: "SKEIN_ROSTER"}); stillSaid(next) {
		t.Errorf("%s would pass unsaid: SKEIN_PROJECT alone is still carried", next.Old)
	}
}

// outsideTool matches the name of a tool skein knows nothing of by itself:
// which one a team uses is on its cards.
var outsideTool = regexp.MustCompile(`(?i)\b(?:gh|github)\b`)

// No skill skein ships and no starter file names gh or GitHub.
//
// What it costs when this fails: a team that keeps its tickets elsewhere has
// agents told to run a command that is not theirs.
func TestNoShippedTextNamesAnOutsideTool(t *testing.T) {
	t.Parallel()
	shipped := map[string]string{}
	for name, text := range hook.Skills() {
		shipped["the skill "+name] = text
	}
	skills := len(shipped)
	for _, p := range passages(t) {
		if strings.HasPrefix(p.path, "internal/kernel/starter/starters/") {
			shipped[p.path] = p.text
		}
	}
	if skills == 0 || len(shipped) == skills {
		t.Fatalf("read %d skills and %d starter files", skills, len(shipped)-skills)
	}
	for what, text := range shipped {
		if found := outsideTool.FindString(text); found != "" {
			t.Errorf("%s names %q", what, found)
		}
	}
	for _, s := range []string{"run `gh issue list`", "a GitHub issue"} {
		if !outsideTool.MatchString(s) {
			t.Errorf("%q passes", s)
		}
	}
	if outsideTool.MatchString("a high ghost") {
		t.Error("a longer word is refused")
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
