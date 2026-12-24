package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/domain/roster"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// The deny globs of one list are one warning, with the first as written, the
// flag it refuses and what to write instead; the globs of another line are
// another, and any other warning keeps its words with its line of the file, a
// file that is not there shows none.
//
// What it costs when this fails: three rules of one line read as three faults,
// or a person is told to write a rule for a flag they never named.
func TestTheDenyRulesOfOneListAreOneWarning(t *testing.T) {
	t.Parallel()
	file := filepath.Join(isolate.TempDir(t), "skein.toml")
	if err := os.WriteFile(file, []byte("[defaults]\n  effort = \"high\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	glob := func(line int, pattern, fix string) roster.Warning {
		return roster.Warning{File: "skein.toml", Line: line, Msg: pattern + denyMark + fix}
	}
	got := settingsOf([]roster.Warning{
		glob(85, "Bash(git push * --no-verify*)", "[rules.a]\ndeny = [\"a\"]\n"),
		glob(85, "Bash(git commit * -n *)", "[rules.b]\ndeny = [\"b\"]\n"),
		glob(85, "Bash(git merge * --no-verify*)", "[rules.c]\ndeny = [\"c\"]\n"),
		glob(90, "Bash(git tag * -f *)", "[rules.d]\ndeny = [\"d\"]\n"),
		{File: "skein.toml", Line: 2, Msg: "effort is what the default gives: remove it"},
		{File: "kinds/gone.toml", Msg: "no agent is of it"},
	}, func(name string) string {
		if name == "skein.toml" {
			return file
		}
		return ""
	}).Warnings
	if len(got) != 4 {
		t.Fatalf("%d warnings, want 4: %+v", len(got), got)
	}
	three := got[0]
	if three.At != "skein.toml:85" || three.Says != "3 deny rules read the whole command line" || three.Now != `deny = ["Bash(git push * --no-verify*)", …]` ||
		!strings.HasPrefix(three.Why, "These 3 rules read the whole command line, so a commit message that mentions --no-verify is refused too.") ||
		three.Fix != "[rules.a]\ndeny = [\"a\"]\n\n[rules.b]\ndeny = [\"b\"]\n\n1 more: skein fleet check prints each." {
		t.Errorf("three globs of a list are %+v", three)
	}
	if one := got[1]; one.Says != "1 deny rule reads the whole command line" || !strings.Contains(one.Why, "mentions -f is refused") || one.Fix != "[rules.d]\ndeny = [\"d\"]" {
		t.Errorf("one glob is %+v", one)
	}
	if other := got[2]; other.Now != `effort = "high"` || other.Path != file || other.Why != "effort is what the default gives: remove it" {
		t.Errorf("another warning is %+v", other)
	}
	if gone := got[3]; gone.At != "kinds/gone.toml" || gone.Path != "" || gone.Now != "" {
		t.Errorf("a warning of a file that is not there is %+v", gone)
	}
}
