package cmd

// What the loop is told of another licence: whether the launcher can carry
// the account, and what a home lacks that the default has. Nothing here
// writes to any home.

import (
	"github.com/birdtable/skein/internal/adapters/account"
	"github.com/birdtable/skein/internal/app/lifecycle"
)

func (st starting) CannotCarry(agent string) (string, bool) {
	l := lifecycle.OnWhich(st.fl.Launcher, agent)
	return l.Name(), l.Capabilities().NoAccount
}

func (st starting) Away(label string) bool {
	h, ok := otherHome(st.fl.found.Homes, label)
	return ok && h.Err == nil
}

func (st starting) Lacks(label string) []string {
	def := defaultFeatures(st.fl.found.Homes)
	h, ok := otherHome(st.fl.found.Homes, label)
	if def == nil || !ok || h.Err != nil {
		return nil
	}
	return account.Differs(h.Label, *def, account.ReadFeatures(h.Dir))
}

// otherHome is the home labelled label when it is not the default one, the
// home skein names "default" whether or not CLAUDE_CONFIG_DIR is set.
func otherHome(homes []account.Home, label string) (account.Home, bool) {
	for _, h := range homes {
		if h.Label == label {
			return h, h.Source != account.FromDefault
		}
	}
	return account.Home{}, false
}
