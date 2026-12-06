// Package teamhooks runs a roster's team hooks on an event (9.2, G-070):
// each [[hook]] whose on is the event and whose scope takes the agent runs
// through its guard (#1840), in the file's order, until one denies. Each run
// is one spool line carrying the hook's name and verdict, with the edge's own
// cost beside it: the bytes the hook puts before the agent and the wall time
// of its run. ToolBefore calls it in the team-hooks slot, after the built-in
// guards, once #1821 lands; other events call it as they are.
package teamhooks

import (
	"context"
	"slices"
	"time"

	"github.com/birdtable/skein/internal/app/hooks"
	"github.com/birdtable/skein/internal/domain/guard"
	"github.com/birdtable/skein/internal/facts/roster/read"
	"github.com/birdtable/skein/internal/facts/spool"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/spec/hookrunner"
)

// The guard word and the data keys of a team hook's spool line.
const (
	GuardWord   = "team-hook"
	KeyGuard    = "guard"
	KeyHook     = "hook"
	KeyDecision = "decision"
	KeyReason   = "reason"
	KeyCut      = "cut"
)

// The decisions a line records.
const (
	Allow = "allow"
	Deny  = "deny"
)

// Deps are what a run of the team hooks reads and writes, each a seam.
type Deps struct {
	// Runner runs a hook's program: internal/adapters/hookrun's Runner in
	// the binary.
	Runner hookrunner.Runner
	// Record writes one spool line of kind and data; the edge binds it to
	// hooks.RecordKind. A failed write is dropped: recording fails open.
	Record func(kind string, data map[string]any) error
	// Now is the clock the cost is read on, nil for none: the line then
	// carries no duration, never 0 (R5).
	Now func() time.Time
}

// Who is the agent an event is of: its name and its kind, "" for a named
// agent.
type Who struct{ Agent, Kind string }

// Run runs every hook of hs whose on is event and whose scope takes who on
// e, in order, and is the first deny's reason, "" when none denies.
func Run(ctx context.Context, d Deps, hs []read.Hook, event string, who Who, e spec.Event) string {
	for _, h := range hs {
		if h.On != event || !takes(h.Scope, who) {
			continue
		}
		var start time.Time
		if d.Now != nil {
			start = d.Now()
		}
		v := guard.RunTeamHook(ctx, d.Runner, teamHook(h), e)
		data := map[string]any{KeyGuard: GuardWord, KeyHook: h.Name, KeyDecision: Allow, KeyReason: v.Reason, KeyCut: v.Cut, hooks.KeyBytesOut: int64(0)}
		if !v.Allow {
			data[KeyDecision], data[hooks.KeyBytesOut] = Deny, int64(len(v.Reason))
		}
		if d.Now != nil {
			if took := d.Now().Sub(start); took >= 0 {
				data[hooks.KeyDuration] = took.Nanoseconds()
			}
		}
		kind := spool.GuardDecision
		if v.Unread {
			kind = spool.GuardUnread
		}
		if d.Record != nil {
			_ = d.Record(kind, data) //nolint:errcheck // R9: a hook that only records fails open
		}
		if !v.Allow {
			return v.Reason
		}
	}
	return ""
}

// takes is whether scope takes who: an empty scope takes every agent, and
// one that names the agent or its kind takes it.
func takes(scope []string, who Who) bool {
	return len(scope) == 0 || slices.Contains(scope, who.Agent) || (who.Kind != "" && slices.Contains(scope, who.Kind))
}

// teamHook is h as its guard runs it.
func teamHook(h read.Hook) guard.TeamHook {
	return guard.TeamHook{
		Name: h.Name, Argv: h.Run, Open: h.Mode == read.ModeOpen, Timeout: h.Timeout,
		Budget: guard.HookBudget{Tokens: h.Budget.Tokens, Ms: h.Budget.Ms},
	}
}
