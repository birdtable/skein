package root

import (
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

// The name after fleet show or fleet start is --fleet's, so every reader of
// the flag has it; one that says otherwise than the flag is refused, and so is
// an empty one.
//
// What it costs when this fails: a command typed for one fleet acts on another.
func TestAFleetsNameAfterTheVerbIsItsFlags(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		line []string
		want string // the fleet, or what the refusal says
		bad  bool
	}{
		{line: nil, want: ""},
		{line: []string{"rules"}, want: "rules"},
		{line: []string{"--fleet", "rules"}, want: "rules"},
		{line: []string{"rules", "--fleet", "rules"}, want: "rules"},
		{line: []string{"rules", "--fleet", "acme"}, want: "two fleets are named", bad: true},
		{line: []string{""}, want: "name is empty", bad: true},
		{line: []string{"rules", "acme"}, want: "at most 1", bad: true},
	} {
		cmd := &cobra.Command{Use: "show [fleet]"}
		cmd.Flags().String(flagFleet, "", "")
		if err := cmd.ParseFlags(c.line); err != nil {
			t.Fatal(err)
		}
		err := fleetAfter(cmd, cmd.Flags().Args())
		switch {
		case c.bad && (err == nil || !strings.Contains(err.Error(), c.want)):
			t.Errorf("%q: %v, want a refusal with %q", c.line, err, c.want)
		case !c.bad && (err != nil || fleetNamed(cmd) != c.want || cmd.Flags().Changed(flagFleet) != (c.want != "")):
			t.Errorf("%q: fleet %q, %v, want %q", c.line, fleetNamed(cmd), err, c.want)
		}
	}
}
