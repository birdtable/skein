package acceptance

import (
	"regexp"
	"testing"
)

// A noun's help lists each of its verbs on one line, with the arguments it
// takes and what it does.
//
// What it costs when this fails: a person reads the list, types the verb bare,
// and learns what it takes from the refusal.
func TestANounsHelpListsEachVerbWithItsArguments(t *testing.T) {
	t.Parallel()
	_, _, run := grown(t)
	for noun, verbs := range map[string][]string{
		"agent": {"attach <name>", "send <name>... [<text>]", "start [<name>...]", "update <name> --lead <agent>"},
		"fleet": {"start [fleet]", "init [<folder>]"},
	} {
		r := run(noun, "--help", "--plain")
		for _, verb := range verbs {
			line := regexp.MustCompile(`(?m)^ +` + regexp.QuoteMeta(verb) + `( \[--flags\])? {2,}[A-Z].*$`)
			if n := len(line.FindAllString(r.Out(), -1)); r.Code != 0 || n != 1 {
				t.Errorf("skein %s --help: exit %d, %d lines of %q, want one:\n%s", noun, r.Code, n, verb, r.Out())
			}
		}
	}
}
