package statusread

import (
	"cmp"
	"context"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// Contexts is each of q's agents' context as skein-engine reads it from
// their transcripts, by agent, through reads; or, where the Engine does
// not answer, none and the line that says no transcript was read, so every
// context is unread, never 0 (R5).
func Contexts(ctx context.Context, reads func(state string) spec.EngineReads, state string, q spec.ContextsAsk) (map[string]spec.ContextReading, []string) {
	if len(q.Agents) == 0 {
		return nil, nil
	}
	if reads == nil {
		return nil, []string{"the agents' contexts: no read of " + spec.EngineTitle + " is wired"}
	}
	ctx, cancel := context.WithTimeout(ctx, EngineDeadline)
	defer cancel()
	got, err := reads(state).Contexts(ctx, q)
	if err != nil {
		return nil, []string{"the agents' contexts: " + spec.EngineTitle + "'s read of their transcripts: " + err.Error()}
	}
	out := make(map[string]spec.ContextReading, len(got))
	for _, g := range got {
		out[g.Agent] = g
	}
	return out, nil
}

// Readings is Contexts with a reading for every agent q asks of: one the
// Engine gave none of is unread, its mode and last text with it, saying why.
func Readings(ctx context.Context, reads func(state string) spec.EngineReads, state string, q spec.ContextsAsk) map[string]spec.ContextReading {
	got, unread := Contexts(ctx, reads, state, q)
	why := cmp.Or(strings.Join(unread, "; "), spec.EngineTitle+" gave no reading of it")
	out := make(map[string]spec.ContextReading, len(q.Agents))
	for _, a := range q.Agents {
		g, ok := got[a.Agent]
		if !ok {
			g = spec.ContextReading{Agent: a.Agent, Unread: why, ModeUnread: why, LastUnread: why}
		}
		out[a.Agent] = g
	}
	return out
}

// LastTextOf is the last text of agent's transcript at a path, as
// skein-engine reads it: "" where it is not read, which a close takes as
// no links.
func LastTextOf(ctx context.Context, reads func(state string) spec.EngineReads, state, project, agent string) func(path string) string {
	return func(path string) string {
		q := spec.ContextsAsk{Project: project, At: time.Now(), Agents: []spec.ContextAsk{{Agent: agent, Binding: &spec.Binding{Transcript: path}, LastText: true}}}
		got, _ := Contexts(ctx, reads, state, q)
		return got[agent].LastText
	}
}

// ContextAskOf asks for the context of c's agent, in session, never reading
// one of others' sessions, with its warning's settings from l.
func ContextAskOf(c contract.Candidate, session string, others map[string]bool, l ContextLimit) spec.ContextAsk {
	return spec.ContextAsk{Agent: c.Agent, Dir: c.Dir, Session: session, Binding: c.Binding, Others: slices.Sorted(maps.Keys(others)),
		Limit: l.Tokens, Share: l.WarnShare, Window: l.Window}
}

// Others is the session ids every agent but name holds, by its record in
// sessions, agent to session, or its binding in cands: agents that share a
// dir share its transcripts, and each reads only its own.
func Others(sessions map[string]string, cands []contract.Candidate, name string) map[string]bool {
	return NewSessionIndex(sessions, cands).Others(name)
}

// manyHolders marks a session id two agents hold in a SessionIndex.
const manyHolders = "\x00"

// A SessionIndex is every session id the agents hold and who holds it, built
// once in one pass over the agents and candidates, so each agent's Others is
// a walk of the ids, not a rebuild of them.
type SessionIndex struct {
	holder map[string]string
}

// NewSessionIndex indexes sessions, agent to session, and the bindings in cands.
func NewSessionIndex(sessions map[string]string, cands []contract.Candidate) *SessionIndex {
	x := &SessionIndex{holder: make(map[string]string, len(sessions)+len(cands))}
	for agent, s := range sessions {
		x.add(s, agent)
	}
	for _, c := range cands {
		if c.Binding != nil {
			x.add(c.Binding.SessionID, c.Agent)
		}
	}
	return x
}

func (x *SessionIndex) add(id, agent string) {
	if id == "" {
		return
	}
	if h, ok := x.holder[id]; ok && h != agent {
		x.holder[id] = manyHolders
		return
	}
	x.holder[id] = agent
}

// Others is the session ids some agent but name holds.
func (x *SessionIndex) Others(name string) map[string]bool {
	out := make(map[string]bool, len(x.holder))
	for id, h := range x.holder {
		if h != name {
			out[id] = true
		}
	}
	return out
}

// HomeDirs are homes' folders, as a ContextsAsk names them.
func HomeDirs(homes []spec.Home) []string {
	out := make([]string, 0, len(homes))
	for _, h := range homes {
		out = append(out, h.Dir)
	}
	return out
}
