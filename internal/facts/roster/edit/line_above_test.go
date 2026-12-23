package edit

import "testing"

// What is removed takes the comment that touches it, and one a blank line
// parts from it stays: that one is the block's before it, or its table's.
//
// What it costs when this fails: skein agent remove deletes a note a person
// wrote about another agent, a team or the whole roster, and says nothing.
func TestARemovalLeavesTheCommentsThatAreNotItsOwn(t *testing.T) {
	t.Parallel()
	team := func(src []byte) ([]byte, error) { return RemoveTeam(src, "core") }
	hub := func(src []byte) ([]byte, error) { return RemoveEntry(src, "hub") }
	for _, c := range []struct {
		name      string
		remove    func([]byte) ([]byte, error)
		src, want string
	}{
		{
			"the block before a team", team,
			"[teams.web]\nshare = 0.5\n# web's lead is set by hand\n\n# core's own\n[teams.core]\nshare = 0.5\n\n# shop's\n[teams.shop]\nshare = 0.1\n",
			"[teams.web]\nshare = 0.5\n# web's lead is set by hand\n\n# shop's\n[teams.shop]\nshare = 0.1\n",
		},
		{
			"a key commented out above the last team", team,
			"cap = 1\n# launcher = \"tmux\"\n\n\n[teams.core]\nshare = 1.0\n",
			"cap = 1\n# launcher = \"tmux\"\n",
		},
		{
			"two notes, one a team's own", team,
			"cap = 1\n\n# the teams\n\n# core, since June\n# and its lead\n[teams.core]\nshare = 1.0\n[agents]\n",
			"cap = 1\n\n# the teams\n\n[agents]\n",
		},
		{
			"the file's first comment", team,
			"# acme's roster\n\n[teams.core]\nshare = 1.0\n\n[agents]\n",
			"# acme's roster\n\n[agents]\n",
		},
		{
			"a comment that touches a team is its own", team,
			"cap = 1\n# core's\n[teams.core]\nshare = 1.0\n",
			"cap = 1\n",
		},
		{
			"the table's comment above its first agent", hub,
			"[agents]\n# Who works here, one line each.\n\n# the hub\nhub = { kind = \"a\" }\nbuilder = { kind = \"b\" }\n",
			"[agents]\n# Who works here, one line each.\n\nbuilder = { kind = \"b\" }\n",
		},
		{
			"an agent commented out above another", hub,
			"[agents]\nweb = { kind = \"b\" }\n# e2e = { kind = \"e\" }\n\nhub = { kind = \"a\" }\n",
			"[agents]\nweb = { kind = \"b\" }\n# e2e = { kind = \"e\" }\n",
		},
		{
			"a note with a blank line on each side", hub,
			"[agents]\nweb = { kind = \"b\" }\n\n# both are Opus\n\nhub = { kind = \"a\" }\n\ne2e = { kind = \"e\" }\n",
			"[agents]\nweb = { kind = \"b\" }\n\n# both are Opus\n\ne2e = { kind = \"e\" }\n",
		},
		{
			"lines that end as Windows ends them", hub,
			"[agents]\r\n# Who works here.\r\n\r\nhub = { kind = \"a\" }\r\nweb = { kind = \"b\" }\r\n",
			"[agents]\r\n# Who works here.\r\n\r\nweb = { kind = \"b\" }\r\n",
		},
	} {
		got, err := c.remove([]byte(c.src))
		if err != nil || string(got) != c.want {
			t.Errorf("%s: %v\n%q\nwant\n%q", c.name, err, got, c.want)
		}
	}
}
