package loop

import (
	"slices"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/plan"
)

// homes is a Starter whose named launcher carries no account, with one home
// away from the default.
type homes struct{ Starter }

func (homes) CannotCarry(agent string) (string, bool) { return "pane", agent == "hub" }
func (homes) Away(home string) bool                   { return home == "work" }
func (homes) Lacks(home string) []string              { return []string{home + " lacks a plugin"} }

// A start is refused only where both hold: the launcher cannot carry the
// account and the home is another one.
//
// What it costs when this fails: a session starts on the default home, on
// the wrong licence.
func TestAStartTheLauncherCannotCarryIsRefused(t *testing.T) {
	t.Parallel()
	at := func(agent, home string) plan.Action {
		return plan.Action{Do: plan.Start, Agent: agent, Acct: spec.Account{Home: home}}
	}
	p := plan.Plan{Actions: []plan.Action{at("hub", "work"), at("hub", "default"), at("builder", "work")}}
	c := &Crew{Start: homes{}}
	c.RefuseNoAccount(&p)
	if a := p.Actions[0]; a.Do != plan.Refused || !strings.Contains(a.Reason, "the pane launcher cannot carry the account, so a start on home work is refused") {
		t.Errorf("hub on work: %s %q", a.Do, a.Reason)
	}
	for _, a := range p.Actions[1:] {
		if a.Do != plan.Start {
			t.Errorf("%s on %s: %s, want a start", a.Agent, a.Acct.Home, a.Do)
		}
	}
	// each home a start still runs in is said once
	if got, want := c.HomeDiffers(p), []string{"default lacks a plugin", "work lacks a plugin"}; !slices.Equal(got, want) {
		t.Errorf("HomeDiffers = %q, want %q", got, want)
	}
}
