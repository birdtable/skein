package claude

import "testing"

// Claim reads the session and the name of a claude command line, skein's
// own and a hand-run resume alike, and nothing of a line that names neither.
func TestClaimReadsTheSessionAndTheName(t *testing.T) {
	t.Parallel()
	const id = "918a89bc-1111-4111-8111-111111111111"
	c := &Claude{}
	if c.Program() != "claude" {
		t.Errorf("program %q", c.Program())
	}
	for _, tc := range []struct {
		argv     []string
		id, name string
	}{
		{[]string{"/u/.local/bin/claude", "--dangerously-skip-permissions", "--resume", id}, id, ""},
		{[]string{"claude", "--resume", "/u/.claude/projects/-w-hub/" + id + ".jsonl", "--name=hub", "--", "--name=not-this"}, id, "hub"},
		{[]string{"claude", "--session-id=" + id, "--name", "scout-1"}, id, "scout-1"},
		{[]string{"claude", "--resume", "--model", "opus"}, "", ""},
		{[]string{"claude", "-r", "fix the login"}, "", ""},
	} {
		if id, name := c.Claim(tc.argv); id != tc.id || name != tc.name {
			t.Errorf("%v: %q %q, want %q %q", tc.argv, id, name, tc.id, tc.name)
		}
	}
}
