package observe

// The hook events as skein-engine's rows hold them: each session's, or
// each agent's, last one.

import (
	"context"
	"slices"
	"time"

	"github.com/birdtable/skein/internal/domain/state/contract"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// HookRows reads one project's last hook events from skein-engine's rows,
// from from to to, of sessions, every session when none are given, with why
// none could be read.
type HookRows func(ctx context.Context, sessions []string, from, to time.Time) ([]spec.LastHook, error)

// lastOf is rows by key, each key's latest: of two rows at the same
// millisecond, the first stands.
func lastOf(rows []spec.LastHook, key func(spec.LastHook) string) map[string]*contract.HookReading {
	out := map[string]*contract.HookReading{}
	for _, r := range rows {
		if had := out[key(r)]; had != nil && !r.At.Truncate(time.Millisecond).After(had.At.Truncate(time.Millisecond)) {
			continue
		}
		out[key(r)] = &contract.HookReading{Session: r.Session, Kind: r.Kind, Detail: r.Why, At: r.At, ToolAfter: r.After}
	}
	return out
}

// RowHooks is each of sessions' last hook event in rows from since on, by
// session, and why none could be read. No sessions, or no rows, is none.
func RowHooks(ctx context.Context, rows HookRows, since time.Time, sessions []string) (map[string]*contract.HookReading, error) {
	if rows == nil || len(sessions) == 0 {
		return nil, nil
	}
	got, err := rows(ctx, sessions, since, time.Now())
	if err != nil {
		return nil, err
	}
	return lastOf(got, func(r spec.LastHook) string { return r.Session }), nil
}

// RowHooksAt is each of q's agents' last hook event in rows by q.At, by
// agent, and why none could be read.
func RowHooksAt(ctx context.Context, rows HookRows, q AtQuery) (map[string]*contract.HookReading, error) {
	if rows == nil {
		return nil, nil
	}
	got, err := rows(ctx, nil, q.From, q.At)
	if err != nil {
		return nil, err
	}
	got = slices.DeleteFunc(slices.Clone(got), func(r spec.LastHook) bool { return !slices.Contains(q.Agents, r.Agent) })
	return lastOf(got, func(r spec.LastHook) string { return r.Agent }), nil
}
