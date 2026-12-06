package gate

import (
	"slices"
	"testing"
)

func TestPushesAreTheRefspecsOfAGitPush(t *testing.T) {
	for _, c := range []struct {
		line string
		want []Push
		ok   bool
	}{
		{"git push", nil, true},
		{"git push origin", nil, true},
		{"git push origin main", []Push{{"main", "main"}}, true},
		{"git push -u --force-with-lease origin HEAD:main", []Push{{"HEAD", "main"}}, true},
		{"git push origin +feat:refs/heads/main other", []Push{{"feat", "main"}, {"other", "other"}}, true},
		{"git push -o ci.skip origin :old", []Push{{"", "old"}}, true},
		{"git push --all origin", nil, false},
		{"git push origin refs/heads/*:refs/heads/*", nil, false},
		{"git pull origin main", nil, false},
	} {
		cmds, err := Commands(c.line)
		if err != nil || len(cmds) != 1 {
			t.Fatalf("%s: %v", c.line, err)
		}
		got, ok := Pushes(cmds[0])
		if ok != c.ok || !slices.Equal(got, c.want) {
			t.Errorf("%s: %v %v, want %v %v", c.line, got, ok, c.want, c.ok)
		}
	}
}

// TestPushRemoteIsTheFirstWordThatIsNoOption: a push's remote is its first
// word past the options and their values, "" for a push naming none and
// for words that are no push read (#2001, which digests a push by it).
//
// What it costs when this fails: a push to another remote is read as the
// same action, or an option's value as the remote.
func TestPushRemoteIsTheFirstWordThatIsNoOption(t *testing.T) {
	t.Parallel()
	for line, want := range map[string]string{
		"git push origin main":                   "origin",
		"git push -o ci.skip --force up main":    "up",
		"git push --repo=/srv/x.git origin main": "origin",
		"git push":                               "",
		"git push --all origin":                  "",
		"git fetch origin":                       "",
	} {
		cmds, err := Commands(line)
		if err != nil || len(cmds) != 1 {
			t.Fatalf("%q: %v %v", line, cmds, err)
		}
		if got := PushRemote(cmds[0]); got != want {
			t.Errorf("PushRemote(%q) = %q, want %q", line, got, want)
		}
	}
}
