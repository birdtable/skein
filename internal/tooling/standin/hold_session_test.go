package standin

import "testing"

// A session's process is told from the other holds, which a program must not
// leave behind.
func TestSessionHoldIsAHoldOnAFolder(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		argv []string
		want bool
	}{
		{[]string{"tmux", holdArg, "/x/sessions/acme_hub"}, true},
		{[]string{"tmux", holdArg, "300"}, false},
		{[]string{"tmux", "new-session", "-d"}, false},
		{nil, false},
	} {
		if got := SessionHold(c.argv); got != c.want {
			t.Errorf("SessionHold(%q) = %t, want %t", c.argv, got, c.want)
		}
	}
}
