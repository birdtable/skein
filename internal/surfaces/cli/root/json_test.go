package root

import (
	"slices"
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

// Every command a person can run takes --json, but for noAnswer's.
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
	listed := noAnswer()
	for _, name := range lack {
		if listed[name] == "" {
			t.Errorf("%s takes no --json: give it one", name)
		}
	}
	for name := range listed {
		if !slices.Contains(lack, name) {
			t.Errorf("%s is listed as taking no --json, and takes it or is gone: take it off noAnswer", name)
		}
	}
}
