package phase

import "fmt"

// Allows is whether state lets role start, and, where repo is not "", a
// push reach repo, with the reason in words: the state check of R4's order
// (decision 51), which a start asks fourth, after the cap, the share and a
// kind's max. A state the roster has no table for allows nothing, and says
// it is unread.
func Allows(state State, role, repo string) (bool, string) {
	switch {
	case !state.Known:
		return false, fmt.Sprintf("phase %q has no [states.%s] table in skein.toml, so what it allows is not known", state.Name, state.Name)
	case !holds(state.Roles, role):
		return false, fmt.Sprintf("phase %s allows no %s", state.named(), role)
	case repo != "" && !holds(state.Repos, repo):
		return false, fmt.Sprintf("phase %s lets no push reach %s", state.named(), repo)
	}
	return true, fmt.Sprintf("phase %s allows %s", state.Name, role)
}

// MayAsk is whether agent, of kind, may ask a person in state: any agent
// while the state is attended, and in an unattended one only an agent its
// ask names, by name or by kind. An unknown state is read as unattended,
// since an unread state may be one.
func MayAsk(state State, agent, kind string) bool {
	if state.Known && !state.Unattended {
		return true
	}
	return state.Known && (holds(state.Ask, agent) || (kind != "" && holds(state.Ask, kind)))
}
