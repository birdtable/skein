//go:build cgo

package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/schema/ddl"
	"github.com/birdtable/skein/schema/record"
)

// rowsDB is a database or one of its connections, as a read asks of it.
type rowsDB interface {
	QueryContext(ctx context.Context, q string, args ...any) (*sql.Rows, error)
}

// Usage is spec.UsageRows' Usage over the fleet's rows.
func (w *Writer) Usage(ctx context.Context, q spec.UsageAsk) (spec.FleetUsage, error) {
	return usageOf(ctx, w.s.db, q)
}

// usageOf is q's answer from db: each agent's tokens over the day and the
// week, then kind_tokens_v and cache_efficiency_v over the week's calls,
// then each agent's tokens on each open item.
func usageOf(ctx context.Context, db rowsDB, q spec.UsageAsk) (spec.FleetUsage, error) {
	out := spec.FleetUsage{Agents: []spec.AgentTokens{}, Kinds: []spec.KindTokens{}, Cache: []spec.CacheUse{}, Items: []spec.ItemTokens{}}
	if err := agentTokens(ctx, db, q, &out); err != nil {
		return spec.FleetUsage{}, fmt.Errorf("read %s's tokens: %w", q.Project, err)
	}
	if err := kindTokens(ctx, db, q, &out); err != nil {
		return spec.FleetUsage{}, fmt.Errorf("read %s's tokens by kind: %w", q.Project, err)
	}
	if err := cacheUse(ctx, db, q, &out); err != nil {
		return spec.FleetUsage{}, fmt.Errorf("read %s's cache use: %w", q.Project, err)
	}
	if err := itemTokens(ctx, db, q, &out); err != nil {
		return spec.FleetUsage{}, fmt.Errorf("read %s's tokens by item: %w", q.Project, err)
	}
	return out, nil
}

// readCall is SQL true where a call's three counted tokens were read.
const readCall = `(c.tokens_in IS NOT NULL AND c.tokens_out IS NOT NULL AND c.cache_write IS NOT NULL)`

func agentTokens(ctx context.Context, db rowsDB, q spec.UsageAsk, out *spec.FleetUsage) (err error) {
	rows, err := db.QueryContext(ctx, `SELECT s.agent,
		sum(CASE WHEN c."at" >= ? AND `+readCall+` THEN c.tokens_in + c.tokens_out + c.cache_write ELSE 0 END),
		sum(CASE WHEN c."at" >= ? AND NOT `+readCall+` THEN 1 ELSE 0 END),
		sum(CASE WHEN `+readCall+` THEN c.tokens_in + c.tokens_out + c.cache_write ELSE 0 END),
		sum(CASE WHEN NOT `+readCall+` THEN 1 ELSE 0 END)
		FROM api_calls c JOIN sessions s ON s.id = c.session_id
		WHERE s.project = ? AND s.agent IS NOT NULL AND c."at" >= ? AND c."at" <= ?
		GROUP BY s.agent ORDER BY s.agent`, q.Day.UTC(), q.Day.UTC(), q.Project, q.Week.UTC(), q.To.UTC())
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	for rows.Next() {
		var a spec.AgentTokens
		if err := rows.Scan(&a.Agent, &a.Day, &a.DayUnread, &a.Week, &a.WeekUnread); err != nil {
			return err
		}
		out.Agents = append(out.Agents, a)
	}
	return rows.Err()
}

func kindTokens(ctx context.Context, db rowsDB, q spec.UsageAsk, out *spec.FleetUsage) (err error) {
	src, err := overWeek("kind_tokens_v")
	if err != nil {
		return err
	}
	rows, err := db.QueryContext(ctx, src+` SELECT agent, kind, tool, sum(actions), sum(out_tokens), sum(in_tokens), sum(in_unread)
		FROM kind_tokens_v WHERE project = ? AND agent IS NOT NULL
		GROUP BY agent, kind, tool ORDER BY agent, kind, coalesce(tool, '')`,
		q.Week.UTC(), q.To.UTC(), q.Project)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	for rows.Next() {
		var k spec.KindTokens
		var tool sql.NullString
		var outT, inT sql.NullFloat64
		if err := rows.Scan(&k.Agent, &k.Kind, &tool, &k.Actions, &outT, &inT, &k.InUnread); err != nil {
			return err
		}
		k.Tool, k.Out, k.In = tool.String, outT.Float64, inT.Float64
		out.Kinds = append(out.Kinds, k)
	}
	return rows.Err()
}

func cacheUse(ctx context.Context, db rowsDB, q spec.UsageAsk, out *spec.FleetUsage) (err error) {
	src, err := overWeek("cache_efficiency_v")
	if err != nil {
		return err
	}
	rows, err := db.QueryContext(ctx, src+` SELECT agent, model, calls, unread_calls, efficiency, model_differs
		FROM cache_efficiency_v WHERE project = ? AND agent IS NOT NULL ORDER BY agent, coalesce(model, '')`,
		q.Week.UTC(), q.To.UTC(), q.Project)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	for rows.Next() {
		var c spec.CacheUse
		var model sql.NullString
		var eff sql.NullFloat64
		var differs sql.NullInt64
		if err := rows.Scan(&c.Agent, &model, &c.Calls, &c.UnreadCalls, &eff, &differs); err != nil {
			return err
		}
		c.Model = model.String
		if eff.Valid {
			c.Efficiency = &eff.Float64
		}
		if differs.Valid {
			d := differs.Int64 == 1
			c.ModelDiffers = &d
		}
		out.Cache = append(out.Cache, c)
	}
	return rows.Err()
}

// overWeek is the WITH that makes the record's view name, and each view it
// reads, over the calls from a first bound time to a second alone.
func overWeek(name string) (string, error) { return withViews(true, name) }

// withViews is the WITH that makes the record's views names, and each view
// they read: the fleet's database keeps no view, so each is rendered for
// DuckDB as a CTE. narrowed puts api_calls first, narrowed to the calls from
// a first bound time to a second.
func withViews(narrowed bool, names ...string) (string, error) {
	views := record.Views()
	var ctes []string
	if narrowed {
		ctes = append(ctes, `api_calls AS (SELECT * FROM main.api_calls WHERE "at" >= ? AND "at" <= ?)`)
	}
	seen := map[string]bool{}
	var add func(string) error
	add = func(n string) error {
		i := slices.IndexFunc(views, func(v record.View) bool { return v.Name == n })
		if i < 0 || seen[n] {
			return nil // a table, or a view already made
		}
		seen[n] = true
		for _, r := range views[i].Reads {
			if err := add(r); err != nil {
				return err
			}
		}
		body, err := ddl.RenderJSON(ddl.DuckDB, views[i].SQL)
		if err != nil {
			return fmt.Errorf("render %s: %w", n, err)
		}
		ctes = append(ctes, n+" AS ("+body+")")
		return nil
	}
	for _, name := range names {
		if err := add(name); err != nil {
			return "", err
		}
		if !seen[name] {
			return "", fmt.Errorf("the record holds no view %s", name)
		}
	}
	return "WITH " + strings.Join(ctes, ",\n"), nil
}

// itemTokens are each agent's tokens on each open item, every call
// call_ticket_v gives the item up to the ask's end: an item with a merged or
// closed outcome is not open.
//
// call_ticket_v picks a ticket for every call of the history, which the
// open items need a part of: a call can land on an open item only through
// a work row of an open ticket that holds its time, or as a subagent's, the
// ticket of its parent's. api_calls is narrowed to those calls first, so the
// view ranks each of them against all of its session's rows as it does
// for the whole history, and gives the same ticket.
func itemTokens(ctx context.Context, db rowsDB, q spec.UsageAsk, out *spec.FleetUsage) (err error) {
	src, err := openItemViews()
	if err != nil {
		return err
	}
	rows, err := db.QueryContext(ctx, src+` SELECT s.agent, t.ticket,
		sum(CASE WHEN `+readCall+` THEN c.tokens_in + c.tokens_out + c.cache_write ELSE 0 END),
		sum(CASE WHEN NOT `+readCall+` THEN 1 ELSE 0 END)
		FROM call_ticket_v t JOIN api_calls c ON c.id = t.call_id JOIN sessions s ON s.id = c.session_id
		WHERE s.project = ? AND s.agent IS NOT NULL AND c."at" <= ?
		  AND NOT EXISTS (SELECT 1 FROM ticket_outcome_v o WHERE o.ticket = t.ticket AND o.ended IN ('merged', 'closed_unmerged'))
		GROUP BY s.agent, t.ticket ORDER BY s.agent, t.ticket`, q.To.UTC(), q.Project, q.To.UTC())
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	for rows.Next() {
		var it spec.ItemTokens
		if err := rows.Scan(&it.Agent, &it.Item, &it.Tokens, &it.UnreadCalls); err != nil {
			return err
		}
		out.Items = append(out.Items, it)
	}
	return rows.Err()
}

// openItemViews is the WITH that makes call_ticket_v and ticket_outcome_v
// over the calls that can be on an open item alone, up to a bound time, the
// first argument of a query that follows it.
func openItemViews() (string, error) {
	outcome, err := withViews(false, "ticket_outcome_v")
	if err != nil {
		return "", err
	}
	rest, err := withViews(false, "call_ticket_v")
	if err != nil {
		return "", err
	}
	const narrowed = `api_calls AS (SELECT c.* FROM main.api_calls c WHERE c."at" <= ? AND (
		c.session_id IN (SELECT id FROM main.sessions WHERE parent_session_id IS NOT NULL)
		OR EXISTS (SELECT 1 FROM (SELECT session_id, from_at, to_at, ticket FROM main.work
			UNION ALL SELECT session_id, from_at, to_at, ticket FROM main.now_work) w
			WHERE w.session_id = c.session_id AND c."at" >= w.from_at AND (w.to_at IS NULL OR c."at" < w.to_at)
			AND NOT EXISTS (SELECT 1 FROM ticket_outcome_v o WHERE o.ticket = w.ticket AND o.ended IN ('merged', 'closed_unmerged')))))`
	// withViews names ticket_outcome_v and each view it reads, then
	// call_ticket_v's, which hold none of the first's.
	return outcome + ",\n" + narrowed + ",\n" + strings.TrimPrefix(rest, "WITH "), nil
}
