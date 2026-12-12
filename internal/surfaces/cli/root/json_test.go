package root

import (
	"slices"
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

// withoutJSON are the commands that take no --json yet. The list only
// shrinks: a command that gains the flag comes off it, and a new command
// brings its own --json rather than a line here.
func withoutJSON() []string {
	return []string{
		"add",
		"adopt",
		"backup",
		"check",
		"config",
		"down",
		"engine log",
		"engine restart",
		"engine start",
		"engine stop",
		"engine web",
		"engine worker",
		"export",
		"hook",
		"hook claude",
		"hook list",
		"init",
		"job stop",
		"job wait",
		"log now",
		"open",
		"park",
		"projects",
		"projects add",
		"projects forget",
		"proven",
		"prune",
		"release",
		"remove",
		"rename",
		"restore",
		"run",
		"send",
		"setup",
		"stop",
		"team",
		"tui",
		"view",
		"wait",
	}
}

// Every command a person can run takes --json, but for the ones listed.
//
// What it costs when this fails: a command arrives that a script can only
// read by taking its words apart, and nobody notices until one does.
func TestEveryCommandTakesJSON(t *testing.T) { //nolint:paralleltest // builds the command tree, which sets the package's rerun
	var lack []string
	var walk func(c *cobra.Command)
	walk = func(c *cobra.Command) {
		for _, sub := range c.Commands() {
			if sub.Hidden || sub.Name() == "help" {
				continue
			}
			if sub.Runnable() && sub.Flags().Lookup("json") == nil {
				lack = append(lack, strings.TrimPrefix(sub.CommandPath(), sub.Root().Name()+" "))
			}
			walk(sub)
		}
	}
	walk(newRoot("dev", ""))
	listed := withoutJSON()
	for _, name := range lack {
		if !slices.Contains(listed, name) {
			t.Errorf("%s takes no --json: give it one", name)
		}
	}
	for _, name := range listed {
		if !slices.Contains(lack, name) {
			t.Errorf("%s is listed as taking no --json, and takes it or is gone: take it off withoutJSON", name)
		}
	}
}
