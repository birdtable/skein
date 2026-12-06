package cmd

import "testing"

// The lines under "name one of the fleets skein knows" are the person's own
// command with only the project added: the agent, the flags, a word that
// needs quoting, and nothing typed at all (#207).
//
// What it costs when this fails: the suggested line is not runnable as
// printed, and `skein park --project acme` parks nothing.
func TestTheSuggestedLinesAreTheCommandAsTyped(t *testing.T) {
	for _, c := range []struct {
		args       []string
		with, bare string
	}{
		{nil, "status --project acme", "status"},
		{[]string{"park", "boss", "--apply"}, "park boss --apply --project acme", "park boss --apply"},
		{[]string{"send", "boss", "hello there"}, "send boss 'hello there' --project acme", "send boss 'hello there'"},
		{[]string{"send", "boss", "--", "--odd"}, "send boss --project acme -- --odd", "send boss -- --odd"},
	} {
		with, bare := ranLine(c.args, "acme")
		if with != c.with || bare != c.bare {
			t.Errorf("%q: got %q and %q, want %q and %q", c.args, with, bare, c.with, c.bare)
		}
	}
}
