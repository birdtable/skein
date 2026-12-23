package phase

import (
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/app/rostertree"
)

// roster is a project's states as skein.toml writes them under the name
// the roster moves to, [states.<name>], each the same table its
// [phases.<name>] held.
const roster = `fleet = "acme"
skein = "0.1"
launcher = "tmux"
cap = 2

[phase]
repo = "acme/hq"
file = "phase.json"

[agents]
hub = { kind = "lead", repo = "acme/hq" }

[states.paused]
roles = ["lead"]
repos = ["acme/hq"]

[states.building]
roles = ["*"]
repos = ["*"]

[states.night]
roles = ["*"]
repos = ["*"]
unattended = true
ask = ["hub", "lead"]
`

// states are the roster's [states.<name>] as its loader reads them, each
// the live state with the decision its phase file cites.
func states(t *testing.T) map[string]State {
	t.Helper()
	got, err := rostertree.ParseRoster("skein.toml", []byte(roster))
	if err != nil {
		t.Fatal(err)
	}
	decisions := map[string]string{"paused": "AC-12", "building": "AC-11", "night": "AC-14"}
	out := map[string]State{}
	for name, s := range got.States {
		out[name] = State{Name: name, Decision: decisions[name], Known: true, Roles: s.Roles, Repos: s.Repos, Unattended: s.Unattended, Ask: s.Ask}
	}
	return out
}

// The phase guard's, the gate's and the ask guard's cases, with
// [states.<name>] in place of [phases.<name>] and the same words: a state
// lets the roles it lists start and a push reach the repos it lists, refuses
// every other naming the decision, and a state the roster has no table for
// allows nothing and says it is unread.
//
// What it costs when this fails: a roster moved to [states] lets a builder
// start in a paused state, or a push reach a repo the state leaves out,
// because the check answers differently from the phase it replaces.
func TestAStateAllowsWhatItsPhaseDid(t *testing.T) {
	t.Parallel()
	s := states(t)
	for _, c := range []struct {
		name       string
		state      State
		role, repo string
		ok         bool
		says       string
	}{
		{"a role the state leaves out", s["paused"], "builder", "", false, "phase paused (AC-12) allows no builder"},
		{"a role it lists", s["paused"], "lead", "", true, "phase paused allows lead"},
		{"any role", s["building"], "builder", "acme/shop", true, "phase building allows builder"},
		{"a push to a repo it leaves out", s["paused"], "lead", "acme/shop", false, "phase paused (AC-12) lets no push reach acme/shop"},
		{"a push to a repo it lists", s["paused"], "lead", "acme/hq", true, "allows lead"},
		{"a state with no table", State{Name: "frozen"}, "lead", "", false, "no [states.frozen] table"},
		{"no role", s["paused"], "", "", false, "allows no "},
	} {
		ok, says := Allows(c.state, c.role, c.repo)
		if ok != c.ok || !strings.Contains(says, c.says) {
			t.Errorf("%s: %v %q, want %v %q", c.name, ok, says, c.ok, c.says)
		}
	}
}

// In an unattended state only the agents, kinds or roles its ask names may
// ask a person; in an attended one anybody may; a state that is not known
// may be unattended, so nobody may.
//
// What it costs when this fails: a builder asks the operator at 02:00 and
// sits at the dialog until morning.
func TestOnlyTheAskListAsksWhileAStateIsUnattended(t *testing.T) {
	t.Parallel()
	s := states(t)
	for _, c := range []struct {
		name        string
		state       State
		agent, kind string
		may         bool
	}{
		{"a builder at night", s["night"], "builder-2", "builder", false},
		{"the hub at night, by name", s["night"], "hub", "", true},
		{"a lead at night, by kind", s["night"], "shop-lead", "lead", true},
		{"a builder while building", s["building"], "builder-2", "builder", true},
		{"a state with no table", State{Name: "frozen"}, "hub", "", false},
	} {
		if got := MayAsk(c.state, c.agent, c.kind); got != c.may {
			t.Errorf("%s: may ask %v, want %v", c.name, got, c.may)
		}
	}
}
