package cmd

import "testing"

// The lines under "name one of the fleets skein knows" are the person's own
// command with only the project added: the agent, the flags, a word that
// needs quoting, and nothing typed at all (#207).
//
// What it costs when this fails: the suggested line is not runnable as
// printed, and `skein agent pause --fleet acme` parks nothing.
func TestTheSuggestedLinesAreTheCommandAsTyped(t *testing.T) {
	for _, c := range []struct {
		args       []string
		with, bare string
	}{
		{nil, "fleet show --fleet acme", "fleet show"},
		{[]string{"agent", "pause", "boss", "--apply"}, "agent pause boss --apply --fleet acme", "agent pause boss --apply"},
		{[]string{"agent", "send", "boss", "hello there"}, "agent send boss 'hello there' --fleet acme", "agent send boss 'hello there'"},
		{[]string{"agent", "send", "boss", "--", "--odd"}, "agent send boss --fleet acme -- --odd", "agent send boss -- --odd"},
	} {
		with, bare := ranLine(c.args, "acme")
		if with != c.with || bare != c.bare {
			t.Errorf("%q: got %q and %q, want %q and %q", c.args, with, bare, c.with, c.bare)
		}
	}
}
