package cmd

// What differs on another licence, said in the plan:
// a home that lacks what the default has, and a launcher that cannot carry
// the account. Nothing here writes to any home.

import (
	"fmt"

	"github.com/birdtable/skein/internal/accounts"
	"github.com/birdtable/skein/internal/app/lifecycle"
	"github.com/birdtable/skein/internal/kernel/ending"
	"github.com/birdtable/skein/internal/plan"
)

// refuseNoAccount refuses each start of p on a home other than the default
// where the agent's launcher cannot carry the account (Caps.NoAccount): it
// would start in the default home, on the wrong licence. Run before the
// folders are planned, so a refused start makes none.
func (fl *crew) refuseNoAccount(p *plan.Plan) {
	for i, a := range p.Actions {
		if !a.Starts() || a.Acct.Home == "" {
			continue
		}
		l := lifecycle.OnWhich(fl.Launcher, a.Agent)
		if !l.Capabilities().NoAccount {
			continue
		}
		if h, ok := otherHome(fl.found.Homes, a.Acct.Home); !ok || h.Err != nil {
			continue
		}
		p.Actions[i].Do, p.Actions[i].Then, p.Actions[i].Dispatch = plan.Refused, "", false
		p.Actions[i].Code, p.Actions[i].Guard = ending.Code(ending.Refused), ""
		p.Actions[i].Reason = fmt.Sprintf("the %s launcher cannot carry the account, so a start on home %s is refused: it would run on the default home", l.Name(), a.Acct.Home)
	}
}

// homeDiffers is, once per home a start of p runs in, what that home lacks
// that the default home has. A warning, never a refusal.
func (fl *crew) homeDiffers(p plan.Plan) []string {
	def := defaultFeatures(fl.found.Homes)
	if def == nil {
		return nil
	}
	var out []string
	said := map[string]bool{}
	for _, a := range p.Actions {
		if !a.Starts() || a.Acct.Home == "" || said[a.Acct.Home] {
			continue
		}
		said[a.Acct.Home] = true
		h, ok := otherHome(fl.found.Homes, a.Acct.Home)
		if !ok || h.Err != nil {
			continue
		}
		out = append(out, accounts.Differs(h.Label, *def, accounts.ReadFeatures(h.Dir))...)
	}
	return out
}

// otherHome is the home labelled label when it is not the default one, the
// home skein names "default" whether or not CLAUDE_CONFIG_DIR is set.
func otherHome(homes []accounts.Home, label string) (accounts.Home, bool) {
	for _, h := range homes {
		if h.Label == label {
			return h, h.Source != accounts.FromDefault
		}
	}
	return accounts.Home{}, false
}
