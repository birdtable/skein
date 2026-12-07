package observe

// The Engine's rows beside the index. The index is read first and a row
// only ever stands for a later event than the index holds: a tie, or an
// older row, keeps the index's. An index that could not be read stays
// unread, whatever the rows say.

import (
	"context"
	"maps"
	"slices"
	"time"

	"github.com/birdtable/skein/internal/domain/state"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// HookRows reads one project's last hook events from skein-engine's rows,
// from from to to, of sessions, every session when none are given, with why
// none could be read.
type HookRows func(ctx context.Context, sessions []string, from, to time.Time) ([]spec.LastHook, error)

// withRows is held, the index's readings by key, with each of rows that is
// later than what it holds under the row's key.
func withRows(held map[string]*state.HookReading, rows []spec.LastHook, key func(spec.LastHook) string) map[string]*state.HookReading {
	if len(rows) == 0 {
		return held
	}
	out := maps.Clone(held)
	if out == nil {
		out = map[string]*state.HookReading{}
	}
	for _, r := range rows {
		// the index keeps milliseconds, so one event's two times are
		// compared as it keeps them
		if had := out[key(r)]; had != nil && !r.At.Truncate(time.Millisecond).After(had.At.Truncate(time.Millisecond)) {
			continue
		}
		out[key(r)] = &state.HookReading{Session: r.Session, Kind: r.Kind, Detail: r.Why, At: r.At, ToolAfter: r.After}
	}
	return out
}

// sessionRows is held, by session, with x's rows of sessions; held alone,
// with why, where they could not be read.
func (x HookIndex) sessionRows(ctx context.Context, held map[string]*state.HookReading, sessions []string, from time.Time) (map[string]*state.HookReading, error) {
	if x.Rows == nil || len(sessions) == 0 {
		return held, nil
	}
	rows, err := x.Rows(ctx, sessions, from, time.Now())
	if err != nil {
		return held, err
	}
	return withRows(held, rows, func(r spec.LastHook) string { return r.Session }), nil
}

// besideIndex is sessionRows where the index was read: rows that could not
// be read add nothing to it.
func (x HookIndex) besideIndex(ctx context.Context, held map[string]*state.HookReading, sessions []string, from time.Time) map[string]*state.HookReading {
	out, _ := x.sessionRows(ctx, held, sessions, from) //nolint:errcheck // what was read without the rows stands
	return out
}

// agentRows is held, by agent, with x's rows of q's agents by q.At, as
// sessionRows is.
func (x HookIndex) agentRows(ctx context.Context, held map[string]*state.HookReading, q AtQuery) (map[string]*state.HookReading, error) {
	if x.Rows == nil {
		return held, nil
	}
	rows, err := x.Rows(ctx, nil, q.From, q.At)
	if err != nil {
		return held, err
	}
	rows = slices.DeleteFunc(slices.Clone(rows), func(r spec.LastHook) bool { return !slices.Contains(q.Agents, r.Agent) })
	return withRows(held, rows, func(r spec.LastHook) string { return r.Agent }), nil
}

// RowHooks is each of sessions' last hook event in rows from since on, by
// session, with no index beside them.
func RowHooks(ctx context.Context, rows HookRows, since time.Time, sessions []string) (map[string]*state.HookReading, error) {
	return HookIndex{Rows: rows}.sessionRows(ctx, nil, sessions, since)
}

// RowHooksAt is each of q's agents' last hook event in rows by q.At, by
// agent.
func RowHooksAt(ctx context.Context, rows HookRows, q AtQuery) (map[string]*state.HookReading, error) {
	return HookIndex{Rows: rows}.agentRows(ctx, nil, q)
}
