package observe

// The hook events as skein-engine's rows hold them: each session's, or
// each agent's, last one.

import (
	"context"
	"slices"
	"time"

	observed "github.com/birdtable/skein/internal/app/observe/contract"
	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// lastOf is rows by key, each key's latest: of two rows at the same
// millisecond, the first stands. asked is the moment the rows were read
// up to.
func lastOf(rows []spec.LastHook, asked time.Time, key func(spec.LastHook) string) map[string]*contract.HookReading {
	out := map[string]*contract.HookReading{}
	for _, r := range rows {
		if had := out[key(r)]; had != nil && !r.At.Truncate(time.Millisecond).After(had.At.Truncate(time.Millisecond)) {
			continue
		}
		out[key(r)] = &contract.HookReading{Session: r.Session, Kind: r.Kind, Detail: r.Why, Call: r.Call, At: r.At, ToolAfter: r.After, Tool: r.Tool,
			Turn: r.Turn, TurnAt: r.TurnAt, TurnWhy: r.TurnWhy, Background: r.Background, Refused: r.Refused, Asked: asked}
	}
	return out
}

// RowHooks is each of sessions' last hook event in rows from since on, by
// session, and why none could be read. No sessions, or no rows, is none.
func RowHooks(ctx context.Context, rows observed.HookRows, since time.Time, sessions []string) (map[string]*contract.HookReading, error) {
	if rows == nil || len(sessions) == 0 {
		return nil, nil
	}
	now := time.Now()
	got, err := rows(ctx, sessions, since, now)
	if err != nil {
		return nil, err
	}
	return lastOf(got, now, func(r spec.LastHook) string { return r.Session }), nil
}

// RowHooksAt is each of q's agents' last hook event in rows by q.At, by
// agent, and why none could be read.
func RowHooksAt(ctx context.Context, rows observed.HookRows, q observed.AtQuery) (map[string]*contract.HookReading, error) {
	if rows == nil {
		return nil, nil
	}
	got, err := rows(ctx, nil, q.From, q.At)
	if err != nil {
		return nil, err
	}
	got = slices.DeleteFunc(slices.Clone(got), func(r spec.LastHook) bool { return !slices.Contains(q.Agents, r.Agent) })
	return lastOf(got, q.At, func(r spec.LastHook) string { return r.Agent }), nil
}
