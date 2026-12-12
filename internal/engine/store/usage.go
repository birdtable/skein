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
// week, then its tokens by kind and the cache's share over the week's
// calls, then its tokens on each open item. The kinds, the cache and the
// items are kind_tokens_v's, cache_efficiency_v's and call_ticket_v's
// answers, read as ordered scans into totals in Go (usage_kinds.go,
// usage_items.go), not through the views.
func usageOf(ctx context.Context, db rowsDB, q spec.UsageAsk) (spec.FleetUsage, error) {
	out := spec.FleetUsage{Agents: []spec.AgentTokens{}, Kinds: []spec.KindTokens{}, Cache: []spec.CacheUse{}, Items: []spec.ItemTokens{}}
	if err := agentTokens(ctx, db, q, &out); err != nil {
		return spec.FleetUsage{}, fmt.Errorf("read %s's tokens: %w", q.Project, err)
	}
	d, err := readItemData(ctx, db)
	if err != nil {
		return spec.FleetUsage{}, fmt.Errorf("read %s's sessions and work: %w", q.Project, err)
	}
	if err := kindsAndCache(ctx, db, q, d.agentsOf(q.Project), &out); err != nil {
		return spec.FleetUsage{}, fmt.Errorf("read %s's tokens by kind: %w", q.Project, err)
	}
	if err := itemTokens(ctx, db, q, d, &out); err != nil {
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

// overWeek is the WITH that makes the record's view name, and each view it
// reads, over the calls from a first bound time to a second alone, and the
// tool calls of those calls alone: action_cost_v windows over tool_calls by
// call, so a tool_calls left whole is the fleet's history held in a hash
// table, where the week's calls drop all but the week's at their join.
func overWeek(name string) (string, error) {
	var w with
	w.raw(`api_calls AS (SELECT * FROM main.api_calls WHERE "at" >= ? AND "at" <= ?)`)
	w.raw(`tool_calls AS (SELECT * FROM main.tool_calls WHERE api_call_id IN (SELECT id FROM api_calls))`)
	if err := w.views(name); err != nil {
		return "", err
	}
	return w.String(), nil
}

// with is a WITH built in order: the fleet's database keeps no view, so
// each of the record's views is rendered for DuckDB as a CTE, after the
// views it reads, and a raw CTE named for a table stands in for the table
// in every view rendered after it.
type with struct {
	ctes []string
	seen map[string]bool
}

// raw adds a CTE as written.
func (w *with) raw(cte string) { w.ctes = append(w.ctes, cte) }

// views adds the record's views names, and each view they read that is not
// added yet.
func (w *with) views(names ...string) error {
	if w.seen == nil {
		w.seen = map[string]bool{}
	}
	all := record.Views()
	var add func(string) error
	add = func(n string) error {
		i := slices.IndexFunc(all, func(v record.View) bool { return v.Name == n })
		if i < 0 || w.seen[n] {
			return nil // a table, or a view already made
		}
		w.seen[n] = true
		for _, r := range all[i].Reads {
			if err := add(r); err != nil {
				return err
			}
		}
		body, err := ddl.RenderJSON(ddl.DuckDB, all[i].SQL)
		if err != nil {
			return fmt.Errorf("render %s: %w", n, err)
		}
		w.ctes = append(w.ctes, n+" AS ("+body+")")
		return nil
	}
	for _, name := range names {
		if err := add(name); err != nil {
			return err
		}
		if !w.seen[name] {
			return fmt.Errorf("the record holds no view %s", name)
		}
	}
	return nil
}

func (w *with) String() string { return "WITH " + strings.Join(w.ctes, ",\n") }
