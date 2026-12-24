package jobs

import (
	"os"
	"strings"
	"testing"
)

// A rule that holds a command reads its program by its command name; one that
// frees it or takes it as proof reads it as written.
func TestOnlyAHoldingJobRuleReadsAProgramByItsCommandName(t *testing.T) {
	t.Parallel()
	held, err := os.ReadFile("testdata/held-programs.txt")
	if err != nil {
		t.Fatal(err)
	}
	for name := range strings.Lines(string(held)) {
		name = strings.TrimRight(name, "\r\n")
		words := []string{name, "test"}
		if !Holds("Bash(npm test *)", words) {
			t.Errorf("%q is not held", name)
		}
		if Rule("Bash(npm test *)", words) {
			t.Errorf("%q is freed", name)
		}
	}
}

// A job rule of a folder's program, or of a glob, holds no other program.
func TestAHoldingJobRuleHoldsNoOtherProgram(t *testing.T) {
	t.Parallel()
	for rule, line := range map[string]string{
		"Bash(npm:*)": "ls", "Bash(scripts/* --prod)": "ls --prod", "Bash(scripts/*:*)": "ls",
		"Bash(*.cmd --prod)": "ls --prod", "Bash(scripts/test:*)": "test -f x", "Bash(scripts/deploy)": "deploy",
	} {
		if Holds(rule, strings.Fields(line)) {
			t.Errorf("%q holds %q", rule, line)
		}
	}
}

// A holding job rule of a folder's program holds it under an ending too.
func TestAFolderJobRuleHoldsItsProgramUnderAnEnding(t *testing.T) {
	t.Parallel()
	listed, err := os.ReadFile("testdata/folder-programs.txt")
	if err != nil {
		t.Fatal(err)
	}
	names := strings.Fields(string(listed))
	own, other := names[0], names[1]
	for _, rule := range []string{"Bash(scripts/deploy *)", "Bash(scripts/deploy:*)"} {
		if !Holds(rule, []string{own, "x"}) {
			t.Errorf("%q does not hold its program", rule)
		}
		if Holds(rule, []string{other, "x"}) || Rule(rule, []string{own, "x"}) {
			t.Errorf("%q holds another's, or frees", rule)
		}
	}
}
