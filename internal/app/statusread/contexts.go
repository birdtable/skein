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
		return nil, []string{"the agents' contexts: no read of skein-engine is wired"}
	}
	ctx, cancel := context.WithTimeout(ctx, EngineDeadline)
	defer cancel()
	got, err := reads(state).Contexts(ctx, q)
	if err != nil {
		return nil, []string{"the agents' contexts: skein-engine's read of their transcripts: " + err.Error()}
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
	why := cmp.Or(strings.Join(unread, "; "), "skein-engine gave no reading of it")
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
func LastTextOf(reads func(state string) spec.EngineReads, state, project, agent string) func(path string) string {
	return func(path string) string {
		q := spec.ContextsAsk{Project: project, At: time.Now(), Agents: []spec.ContextAsk{{Agent: agent, Binding: &spec.Binding{Transcript: path}, LastText: true}}}
		got, _ := Contexts(context.Background(), reads, state, q) //nolint:forbidigo // a close's ledger line takes no context; EngineDeadline bounds the read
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
	out := map[string]bool{}
	for agent, s := range sessions {
		if agent != name && s != "" {
			out[s] = true
		}
	}
	for _, c := range cands {
		if c.Agent != name && c.Binding != nil && c.Binding.SessionID != "" {
			out[c.Binding.SessionID] = true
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
