package cmd

import (
	"strings"
	"testing"
)

// The rounds say how the roster stands against its origin, and what they
// could not read of the agents' contexts, when it changes and not again.
//
// What it costs when this fails: the watch's log says one line every round,
// or never says that what it warned of is over.
//
//nolint:paralleltest // serial: it reads what the process prints
func TestAWatchSaysAStandingOnceUntilItChanges(t *testing.T) {
	fl := &crew{}
	var lag toldRoster
	var contexts toldContexts
	const none = "the agents' contexts: skein-engine did not answer"
	for i, c := range []struct {
		say  func()
		want string // "" for nothing said
	}{
		{func() { lag.say(fl, "", "") }, ""},
		{func() { lag.say(fl, "2 commits behind", "") }, "2 commits behind"},
		{func() { lag.say(fl, "2 commits behind", "") }, ""},
		{func() { lag.say(fl, "", "git did not answer") }, "roster lag not read: git did not answer"},
		{func() { lag.say(fl, "", "") }, "roster is in step with its origin again"},
		{func() { lag.say(fl, "", "") }, ""},
		{func() { contexts.say(fl, []string{"the session list: unread"}) }, ""},
		{func() { contexts.say(fl, []string{none}) }, none},
		{func() { contexts.say(fl, []string{none}) }, ""},
		{func() { contexts.say(fl, nil) }, ""},
		{func() { contexts.say(fl, []string{none}) }, none},
	} {
		out, _ := capture(t, func() int { c.say(); return 0 })
		if c.want == "" && out != "" || !strings.Contains(strings.Join(strings.Fields(out), " "), c.want) {
			t.Errorf("step %d said %q, want %q", i, out, c.want)
		}
	}
}
