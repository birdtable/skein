package gate

import (
	"os"
	"strings"
	"testing"
)

// A rule that holds a program reads it by its command name.
func TestADenyReadsAProgramByItsCommandName(t *testing.T) {
	t.Parallel()
	const rule = "npm publish *"
	held, err := os.ReadFile("testdata/held-lines.txt")
	if err != nil {
		t.Fatal(err)
	}
	for line := range strings.Lines(string(held)) {
		line = strings.TrimRight(line, "\r\n")
		if got, _, _ := Gated([]string{rule}, line); got != rule {
			t.Errorf("%q is not held", line)
		}
	}
	for _, line := range []string{"npm.ps1 publish x", "npmx publish x", "npm.cmd install", "log::info publish x"} {
		if got, _, err := Gated([]string{rule}, line); got != "" || err != nil {
			t.Errorf("%q is held by %q (%v)", line, got, err)
		}
	}
}

// Match reads it so too, for the guards that ask it of one command.
func TestAMatchReadsAProgramByItsCommandName(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"npm.exe::$DATA", "NPM.CMD:x", "npm::$DATA"} {
		if !Match("npm publish *", []string{name, "publish"}) {
			t.Errorf("%q is not held", name)
		}
	}
}

// A rule whose program has a folder, or is a glob only once its ending is off,
// is read as written, so it holds no other program.
func TestARuleIsNotReadByANameThatHoldsOtherPrograms(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		rule  string
		words []string
	}{
		{"npm:*", []string{"ls"}},
		{"scripts/* --prod", []string{"ls", "--prod"}},
		{"scripts/*:*", []string{"ls"}},
		{"scripts/test:*", []string{"test", "-f", "x"}},
		{"scripts/deploy", []string{"deploy"}},
	} {
		if Match(tc.rule, tc.words) {
			t.Errorf("%q holds %q", tc.rule, tc.words)
		}
		line := strings.Join(tc.words, " ")
		if got, _, err := Gated([]string{tc.rule}, line); got != "" || err != nil {
			t.Errorf("%q: %q is held by %q (%v)", tc.rule, line, got, err)
		}
	}
	if !Match("npm* publish", []string{"npm.com", "publish"}) {
		t.Error("a glob written whole is not read by name")
	}
}

// A rule of a folder's program holds it under an ending too, and no other
// folder's program of that name.
func TestAFolderRuleHoldsItsOwnFoldersProgramOnly(t *testing.T) {
	t.Parallel()
	const rule = "scripts/deploy *"
	listed, err := os.ReadFile("testdata/folder-programs.txt")
	if err != nil {
		t.Fatal(err)
	}
	names := strings.Fields(string(listed))
	own := names[0]
	if !Match(rule, []string{own, "x"}) {
		t.Errorf("%q is not held", own)
	}
	if got, _, _ := Gated([]string{rule}, own+" x"); got != rule {
		t.Error("the line is not held")
	}
	for _, name := range names[1:] {
		if Match(rule, []string{name, "x"}) {
			t.Errorf("%q is held", name)
		}
	}
}
