package denyglob

import (
	"os"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/domain/gate"
	"github.com/birdtable/skein/internal/domain/roster/internal/check/rules"
	"github.com/birdtable/skein/internal/facts/roster/read"
)

// roster is the deny list of testdata/skein.toml as the roster's reader
// reads it, each pattern at the line it is written on.
func roster(t *testing.T) []Deny {
	t.Helper()
	src, err := os.ReadFile("testdata/skein.toml")
	if err != nil {
		t.Fatal(err)
	}
	tree, err := read.Tree("skein.toml", src)
	if err != nil {
		t.Fatal(err)
	}
	defaults, _ := tree["defaults"].(map[string]any)
	list, _ := defaults["deny"].([]any)
	lines := strings.Split(string(src), "\n")
	var out []Deny
	for _, v := range list {
		p, _ := v.(string)
		line := 0
		for i, l := range lines {
			if strings.Contains(l, `"`+p+`"`) {
				line = i + 1
				break
			}
		}
		out = append(out, Deny{File: "skein.toml", Line: line, Pattern: p})
	}
	if len(out) == 0 {
		t.Fatal("testdata/skein.toml: no deny list read")
	}
	return out
}

// G-599's roster warns once for each Bash deny with a flag between
// wildcards, which Claude's glob matches anywhere in the command, a commit
// message too, naming the glob's line and the [rules] table that matches
// the flag on the argv instead.
//
// What it costs when this fails: a fleet keeps a deny that refuses every
// commit whose message names --no-verify, and nothing tells it why or what
// to write instead.
func TestAFlagBetweenWildcardsWarnsWithARule(t *testing.T) {
	t.Parallel()
	got := Check(roster(t))
	var texts []string
	for _, f := range got {
		texts = append(texts, f.String())
	}
	want := []string{
		"skein.toml:7: warning: Bash(git commit *--no-verify*): " + Text + ":\n" +
			"[rules.git_commit_no_verify]\ndeny = [\"Bash(git commit * --no-verify *)\"]\nsay = \"run git commit without --no-verify\"\n",
		"skein.toml:8: warning: Bash(git commit * --no-verify*): " + Text + ":\n" +
			"[rules.git_commit_no_verify]\ndeny = [\"Bash(git commit * --no-verify *)\"]\nsay = \"run git commit without --no-verify\"\n",
		"skein.toml:9: warning: Bash(git commit * -n *): " + Text + ":\n" +
			"[rules.git_commit_n]\ndeny = [\"Bash(git commit * -n *)\"]\nsay = \"run git commit without -n\"\n",
		"skein.toml:10: warning: Bash(git push * --no-verify*): " + Text + ":\n" +
			"[rules.git_push_no_verify]\ndeny = [\"Bash(git push * --no-verify *)\"]\nsay = \"run git push without --no-verify\"\n",
	}
	if !reflect.DeepEqual(texts, want) {
		t.Errorf("findings:\n got %q\nwant %q", texts, want)
	}
}

// A deny with no flag, or a flag with no wildcard before it or after it,
// is no such glob, and check says nothing of it.
//
// What it costs when this fails: check warns on a deny that is right as it
// is, and a fleet learns to read past the warning.
func TestADenyWithNoFlagBetweenWildcardsPasses(t *testing.T) {
	t.Parallel()
	for _, p := range []string{
		"Bash(git commit *)",
		"Bash(git commit -n*)",
		"Bash(git push --force *)",
		"Bash(git push * +*)",
		"Bash(*; pkill *)",
		"Bash(rm -rf /*)",
		"Bash(* --no-verify*)",
		"Edit(*--no-verify*)",
	} {
		if got := Check([]Deny{{File: "skein.toml", Line: 1, Pattern: p}}); len(got) != 0 {
			t.Errorf("%s: %v", p, got)
		}
	}
}

// Each suggestion is a [rules] table the roster's reader reads as one rule
// with no finding, and that check/rules passes with no finding: pasted in
// as it is, it holds.
//
// What it costs when this fails: the warning tells a fleet to paste a
// table that check then refuses, or reads as a rule that holds nothing.
func TestTheSuggestionIsARuleCheckReads(t *testing.T) {
	t.Parallel()
	finds := Check(roster(t))
	if len(finds) == 0 {
		t.Fatal("no suggestion to read")
	}
	for _, f := range finds {
		got, rfinds, err := read.Rules(read.Project, "skein.toml", []byte(f.Suggestion))
		if err != nil || len(rfinds) != 0 || len(got) != 1 {
			t.Errorf("%s: read %d rules, findings %v, error %v", f.Suggestion, len(got), rfinds, err)
			continue
		}
		r := got[0]
		if checked := rules.Check([]rules.Rule{{Key: r.Key, File: r.At.File, Line: r.At.Line, Deny: r.Deny, Say: r.Say, Mode: r.Mode}}); len(checked) != 0 {
			t.Errorf("%s: check/rules says %v", f.Suggestion, checked)
		}
		if _, flag, ok := Shape(f.Pattern); !ok || !strings.Contains(r.Deny[0], " "+flag+" ") {
			t.Errorf("%s: the rule %v does not hold the flag as a word of its own", f.Pattern, r.Deny)
		}
	}
}

// wholeLine is how the runtime reads a plain Bash deny: the pattern, its *
// any run of characters, over the whole command line from its start. It is
// this test's model of the glob, held to what was seen: the hook-skip globs
// refused a no-edit commit only when a command chained after it took -n.
func wholeLine(pattern, line string) bool {
	body := strings.TrimSuffix(strings.TrimPrefix(pattern, "Bash("), ")")
	parts := strings.Split(body, "*")
	if !strings.HasPrefix(line, parts[0]) {
		return false
	}
	rest := line[len(parts[0]):]
	for i, p := range parts[1:] {
		if i == len(parts)-2 {
			return strings.HasSuffix(rest, p)
		}
		at := strings.Index(rest, p)
		if at < 0 {
			return false
		}
		rest = rest[at+len(p):]
	}
	return rest == ""
}

// The rules this package suggests for the hook-skip globs hold each line
// as skein's gate reads it, one command at a time on its argv: a merge
// commit with no editor passes, alone and chained to commands that take a
// -n of their own, and every spelling that skips a hook is refused, chained
// or not. The glob each rule replaces refuses the seen line, the commit
// --no-edit chained to sysctl -n, because the runtime reads it whole.
//
// What it costs when this fails: a seat's merge commit is refused with no
// hook skipped, and an unattended run stalls on it, or a real skip of the
// hooks passes the rule the warning told a fleet to paste.
func TestTheSuggestedRulesPassAMergeAndRefuseEverySkip(t *testing.T) {
	t.Parallel()
	globs := []string{"Bash(git commit *--no-verify*)", "Bash(git commit * -n *)", "Bash(git push * --no-verify*)"}
	var rules []string
	for _, g := range globs {
		cmd, flag, ok := Shape(g)
		if !ok {
			t.Fatalf("%s: no flag between wildcards", g)
		}
		rules = append(rules, "Bash("+cmd+" * "+flag+" *)")
	}
	for _, f := range Check([]Deny{{File: "skein.toml", Line: 1, Pattern: globs[0]}, {File: "skein.toml", Line: 2, Pattern: globs[1]}, {File: "skein.toml", Line: 3, Pattern: globs[2]}}) {
		if !strings.Contains(f.Suggestion, strconv.Quote(rules[f.Line-1])) {
			t.Fatalf("%s: the suggestion %q does not deny %s", f.Pattern, f.Suggestion, rules[f.Line-1])
		}
	}
	seen := `git commit -q --no-edit 2>&1 | grep -E " red|summary\] pre-commit:"; git log --oneline -1; sysctl -n vm.loadavg`
	pass := []string{
		`git commit -q --no-edit`,
		`git merge --no-ff --no-edit origin/main`,
		seen,
		`git commit -q --no-edit 2>&1 | grep " red"; sysctl -n vm.loadavg`,
		`git commit --no-edit | tail -n 3`,
		`git add -A && git commit -q --no-edit && git log -n 1`,
		`git commit -m "docs: never --no-verify, never -n"`,
		`git push origin HEAD`,
	}
	refuse := []string{
		`git commit -n -m "fix: the cap"`,
		`git commit --no-verify -m "fix: the cap"`,
		`git commit -q --no-edit -n`,
		`git commit -qn --no-edit`,
		`git commit --no-verif --no-edit`,
		`cd /tmp/x && git commit -n --no-edit`,
		`git commit -q --no-edit 2>&1 | tail -n 3; git commit -n -m "fix: the cap"`,
		`git push --no-verify`,
		`git push origin HEAD --no-verify | tail -n 2`,
	}
	patterns := gate.Patterns(rules, nil)
	for _, l := range pass {
		if rule, _, err := gate.Gated(patterns, l); rule != "" || err != nil {
			t.Errorf("must pass: %q is refused by %q (%v)", l, rule, err)
		}
	}
	for _, l := range refuse {
		if rule, _, err := gate.Gated(patterns, l); rule == "" && err == nil {
			t.Errorf("must be refused: %q passes %v", l, rules)
		}
	}
	if !wholeLine(globs[1], seen) {
		t.Errorf("the glob %s, read whole, lets %q through: it was refused", globs[1], seen)
	}
	if wholeLine(globs[1], `git commit -q --no-edit`) {
		t.Errorf("the glob %s, read whole, refuses a no-edit commit alone: it passed", globs[1])
	}
}
