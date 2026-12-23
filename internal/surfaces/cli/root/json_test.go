package root

import (
	"slices"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"github.com/birdtable/skein/internal/kernel/names"
)

// Every command answers --json, but for noAnswer's and what is under one of
// them, and no command declares the flag again (it is the root's).
//
// What it costs when this fails: a command arrives that a script can only
// read by taking its words apart, and nobody notices until one does.
func TestEveryCommandTakesJSON(t *testing.T) { //nolint:paralleltest // builds the command tree, which sets the package's rerun
	var lack []string
	root := newRoot("dev", "")
	var walk func(c *cobra.Command)
	walk = func(c *cobra.Command) {
		for _, sub := range c.Commands() {
			walk(sub)
		}
		if c.DisableFlagParsing { // the line is another program's, or a retired name's
			return
		}
		if c != root && c.LocalNonPersistentFlags().Lookup(flagJSON) != nil {
			t.Errorf("%s declares a --json of its own: ownJSON reads the root's", c.CommandPath())
		}
		path := pathOf(c)
		noun, _, _ := strings.Cut(path, " ")
		switch _, listed := noAnswer()[noun]; {
		case hasJSON(c) && listed && noun == path:
			t.Errorf("%q is listed as having no --json, and answers it: take it off noAnswer", path)
		case hasJSON(c):
		case !listed:
			t.Errorf("%s has no answer to --json: give it one", c.CommandPath())
		default:
			lack = append(lack, path)
		}
	}
	walk(root)
	for name := range noAnswer() {
		if !slices.Contains(lack, name) {
			t.Errorf("%q is listed as having no --json, and is gone or answers it: take it off noAnswer", name)
		}
	}
}

// A command with no answer to --json refuses it, exit 2, and says why: one
// that runs nothing too, whose help cobra would print instead.
//
// What it costs when this fails: a script asks for JSON, reads a page of help
// as its answer and sees exit 0.
func TestACommandWithNoJSONRefusesIt(t *testing.T) { //nolint:paralleltest // it swaps os.Args and the process's streams, as the binary has them
	for line, why := range map[string]string{
		"--json":                  noAnswer()[""],
		"log --json":              noAnswer()[names.Log],
		"--json log":              noAnswer()[names.Log],
		"completion --json":       noAnswer()["completion"],
		"completion bash --json":  noAnswer()["completion"],
		"help --json":             noAnswer()["help"],
		"hook claude Stop --json": noAnswer()[names.Hook],
	} {
		out, errOut, code := runStreams(t, strings.Fields(line))
		if code != 2 || out != "" || !strings.Contains(errOut, "has no --json: "+why) {
			t.Errorf("skein %s: exit %d, want 2 and %q on stderr alone\n%s\n%s", line, code, why, out, errOut)
		}
	}
	if out, errOut, code := runStreams(t, []string{"--json", "version"}); code != 0 || !strings.HasPrefix(out, "{") {
		t.Errorf("--json before the command: exit %d\n%s\n%s", code, out, errOut)
	}
}
