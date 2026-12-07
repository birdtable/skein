package read

// A past moment's state: each agent's last
// hook event by then, read from the index as the live state's is, by the
// same rule (state.Past). The hook events are the one source a past
// moment has: the session list and the records say only what runs now.

import (
	"fmt"
	"path/filepath"
	"time"

	"github.com/birdtable/skein/internal/app/observe"
	"github.com/birdtable/skein/internal/domain/state"
	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/index"
)

// pastHooks are the hook events read for one past moment, read once for
// every agent the snapshot asks about.
type pastHooks struct {
	at    time.Time
	read  bool
	hooks map[string]*state.HookReading
	err   error
}

// hooksAt are each of the project's agents' last hook events at at, and
// why they could not be read: a moment before the first the index holds
// them for, which is the later of the index's keep and the spool's first
// day, an index behind the spool, or no index.
func (p *project) hooksAt(at time.Time) (map[string]*state.HookReading, error) {
	if p.past.read && p.past.at.Equal(at) {
		return p.past.hooks, p.past.err
	}
	from := p.w.now.Add(-index.EventsKeep)
	if p.spoolFrom != nil && p.spoolFrom.After(from) {
		from = *p.spoolFrom
	}
	agents := make([]string, 0, len(p.agents))
	for _, ag := range p.agents {
		agents = append(agents, ag.a.Name)
	}
	dir := filepath.Join(p.w.r.cfg.Dirs.State, p.f.Project, "events")
	hooks, err := observe.HooksAt(p.w.ctx, p.w.hookIndex(p.f.Project), []string{dir}, observe.AtQuery{Project: p.f.Project, Agents: agents, From: from, At: at})
	p.past = pastHooks{at: at, read: true, hooks: hooks, err: err}
	return hooks, err
}

// pastState is ag's state at the past moment at, from its last hook event
// by then; unknown, saying why, where none could be read or none says.
func (p *project) pastState(ag *agent, at time.Time) state.Derived {
	if !p.spool {
		return state.Derived{State: contract.Unknown, Why: "the project has no spool, whose hook events are the one source of a past moment's state"}
	}
	hooks, err := p.hooksAt(at)
	if err != nil {
		return state.Derived{State: contract.Unknown, Why: "its hook events at that moment are not read: " + err.Error()}
	}
	h := hooks[ag.a.Name]
	if d, ok := state.Past(h); ok {
		return d
	}
	if h != nil {
		return state.Derived{State: contract.Unknown, Why: fmt.Sprintf("its last hook event by then, %s at %s, says no state", h.Kind, h.At.UTC().Format(time.RFC3339))}
	}
	return state.Derived{State: contract.Unknown, Why: "no hook event of it in the days the index holds, up to that moment"}
}
