package cmd

import (
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/domain/roster"
)

// A person's command typed in an agent's session carries that agent's
// SKEIN_AGENT, so another project's start is refused as the agent's; the
// refusal says the command ran in that session and where a person runs it.
//
// What it costs when this fails: a person told they may not start a fleet
// reads a rule and no way out, and tries the same line again.
func TestAnotherProjectsRefusalSaysWhyAndWhereAPersonRunsIt(t *testing.T) {
	t.Parallel()
	fl := &crew{}
	fl.Roster = &roster.Formation{Project: "acme"}
	got := authority(fl, "shop", "hub", "start", []string{"builder-3"})
	for _, want := range []string{"hub is shop's agent, not acme's. Here only acme's top agent", "This ran in hub's session (SKEIN_AGENT=hub)", "run it from a terminal outside any agent session."} {
		if !strings.Contains(got, want) {
			t.Errorf("refusal %q lacks %q", got, want)
		}
	}
}
