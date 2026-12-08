package read

// A past moment's state: each agent's last
// hook event by then, read from skein-engine's rows as the live state's is,
// by the same rule (contract.Rules.Past). The hook events are the one source a past
// moment has: the session list and the records say only what runs now.

import (
	"fmt"
	"time"

	"github.com/birdtable/skein/internal/app/observe"
	"github.com/birdtable/skein/internal/domain/state/contract"
)

// pastHooks are the hook events read for one past moment, read once for
// every agent the snapshot asks about.
type pastHooks struct {
	at    time.Time
	read  bool
	hooks map[string]*contract.HookReading
	err   error
}

// pastReach is how far before a past moment its agents' last hook events
// are looked for: a week. An agent with no hook event in the week before
// it has none at that moment.
const pastReach = 7 * 24 * time.Hour

// hooksAt are each of the project's agents' last hook events at at, from
// the days up to it.
func (p *project) hooksAt(at time.Time) map[string]*contract.HookReading {
	if p.past.read && p.past.at.Equal(at) {
		return p.past.hooks
	}
	agents := make([]string, 0, len(p.agents))
	for _, ag := range p.agents {
		agents = append(agents, ag.a.Name)
	}
	hooks, err := observe.RowHooksAt(p.w.ctx, p.w.hookRows(p.f.Project), observe.AtQuery{Project: p.f.Project, Agents: agents, From: at.Add(-pastReach), At: at})
	p.past = pastHooks{at: at, read: true, hooks: hooks, err: err}
	return hooks
}

// pastState is ag's state at the past moment at, from its last hook event
// by then; unknown, saying why, where none was read or it says none.
func (p *project) pastState(ag *agent, at time.Time) contract.Derived {
	rules := p.w.r.cfg.States
	if rules == nil {
		return contract.Derived{State: contract.Unknown, Why: "this view was given no state rules, so no past state is read"}
	}
	h := p.hooksAt(at)[ag.a.Name]
	if d, ok := rules.Past(h); ok {
		return d
	}
	if h != nil {
		return contract.Derived{State: contract.Unknown, Why: fmt.Sprintf("its last hook event by then, %s at %s, says no state", h.Kind, h.At.UTC().Format(time.RFC3339))}
	}
	return contract.Derived{State: contract.Unknown, Why: "no hook event of it read from skein-engine, up to that moment"}
}
