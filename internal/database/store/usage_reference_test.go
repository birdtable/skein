//go:build cgo

package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"reflect"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// skein fleet usage's streamed read answers as the record's views do: the kinds
// as kind_tokens_v, the cache use as cache_efficiency_v and the open items
// as call_ticket_v and ticket_outcome_v, over the views' own data set and
// over a made-up fleet with subagents, merged items and a call whose
// tokens were not read, at several windows.
//
// What it costs when this fails: skein fleet usage's budgets and the night's
// numbers say something the record's views do not, or a change to a view
// is never followed by the read.
func TestUsageStreamAnswersAsTheViews(t *testing.T) {
	t.Parallel()
	to := time.UnixMilli(1795141200000)
	fixtures := viewDB(t, workViews)
	fleetTo := time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)
	fleet := filledDB(t, "1GiB", fleetTo, fleetShape{sessions: 30, apart: 40 * time.Minute, merged: 6, subagentEvery: 4})
	for _, q := range []string{
		`UPDATE api_calls SET tokens_in = NULL WHERE seq % 97 = 3`,
		`UPDATE api_calls SET cache_write = NULL WHERE seq % 89 = 5`,
		`UPDATE tool_calls SET tool = 'Read', result_bytes = NULL WHERE at_offset % 5 = 1`,
		`DELETE FROM tool_calls WHERE at_offset % 7 = 2 AND spawned_session_id IS NULL`,
		`INSERT INTO tool_calls (id, api_call_id, session_id, "at", tool, result_bytes, source_id, at_offset)
		 SELECT 'b' || id, api_call_id, session_id, "at", 'mcp__x__y', 300, 2, at_offset + 1000000 FROM tool_calls WHERE at_offset % 11 = 4`,
		`INSERT INTO work (session_id, how, from_at, to_at, ticket, source_id, at_offset)
		 SELECT id, 'dispatch', started_at + INTERVAL 10 MINUTE, started_at + INTERVAL 20 MINUTE, 'item-d' || substr(id, 2), 5, 0
		   FROM sessions WHERE parent_session_id IS NULL AND substr(id, 2)::INT % 3 = 0`,
	} {
		if _, err := fleet.ExecContext(t.Context(), q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	cases := []struct {
		name string
		db   *sql.DB
		q    spec.UsageAsk
	}{
		{"fixtures, the week", fixtures, spec.UsageAsk{Project: "acme", Day: to.Add(-2 * time.Hour), Week: to.Add(-7 * 24 * time.Hour), To: to}},
		{"fixtures, two hours", fixtures, spec.UsageAsk{Project: "acme", Day: to.Add(-2 * time.Hour), Week: to.Add(-2 * time.Hour), To: to}},
		{"fixtures, ended early", fixtures, spec.UsageAsk{Project: "acme", Day: to.Add(-3 * time.Hour), Week: to.Add(-3 * time.Hour), To: to.Add(-90 * time.Minute)}},
		{"fleet, the week", fleet, spec.UsageAsk{Project: "acme", Day: fleetTo.Add(-6 * time.Hour), Week: fleetTo.Add(-7 * 24 * time.Hour), To: fleetTo}},
		{"fleet, mid session", fleet, spec.UsageAsk{Project: "acme", Day: fleetTo.Add(-5 * time.Hour), Week: fleetTo.Add(-9*time.Hour - 7*time.Minute), To: fleetTo.Add(-3*time.Hour - 11*time.Minute)}},
	}
	for _, c := range cases {
		got, err := usageOf(t.Context(), c.db, c.q)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		want, err := usageByViews(t.Context(), c.db, c.q)
		if err != nil {
			t.Fatalf("%s, by the views: %v", c.name, err)
		}
		if len(want.Kinds) == 0 || len(want.Items) == 0 {
			t.Fatalf("%s: the views answer no kinds or no items, so the case compares nothing: %+v", c.name, want)
		}
		if !sameUsage(got, want) {
			t.Errorf("%s: the stream answers\n%+v\nthe views\n%+v", c.name, got, want)
		}
	}
}

// sameUsage is whether two answers are the same, their shares equal to a
// part in 1e9: the views and the stream add the same shares in another
// order.
func sameUsage(a, b spec.FleetUsage) bool {
	if !reflect.DeepEqual(a.Agents, b.Agents) || !reflect.DeepEqual(a.Cache, b.Cache) || !reflect.DeepEqual(a.Items, b.Items) || len(a.Kinds) != len(b.Kinds) {
		return false
	}
	near := func(x, y float64) bool { return math.Abs(x-y) <= 1e-9*math.Max(1, math.Max(math.Abs(x), math.Abs(y))) }
	for i, k := range a.Kinds {
		w := b.Kinds[i]
		if k.Agent != w.Agent || k.Kind != w.Kind || k.Tool != w.Tool || k.Actions != w.Actions || k.InUnread != w.InUnread || !near(k.Out, w.Out) || !near(k.In, w.In) {
			return false
		}
	}
	return true
}

// usageByViews is skein fleet usage's answer read through the record's views,
// as the store read it before the streamed read: the reference the
// stream is held to.
func usageByViews(ctx context.Context, db rowsDB, q spec.UsageAsk) (spec.FleetUsage, error) {
	out := spec.FleetUsage{Agents: []spec.AgentTokens{}, Kinds: []spec.KindTokens{}, Cache: []spec.CacheUse{}, Items: []spec.ItemTokens{}}
	err := errors.Join(agentTokens(ctx, db, q, &out), viewsKindTokens(ctx, db, q, &out),
		viewsCacheUse(ctx, db, q, &out), viewsItemTokens(ctx, db, q, &out))
	if err != nil {
		return spec.FleetUsage{}, fmt.Errorf("read %s by the views: %w", q.Project, err)
	}
	return out, nil
}

func viewsKindTokens(ctx context.Context, db rowsDB, q spec.UsageAsk, out *spec.FleetUsage) (err error) {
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

func viewsCacheUse(ctx context.Context, db rowsDB, q spec.UsageAsk, out *spec.FleetUsage) (err error) {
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

// viewsOpenCalls stands in for api_calls in the item read: the calls up to the
// ask's end of the project's claimed sessions that can give an open item
// a call, a session with a work row or NOW line on an item not merged or
// closed, and a subagent, whose item is its parent's. call_ticket_v picks a
// call's item from its own session's rows alone, so a call of any other
// session gives no open item, and leaving it out changes no total: it
// keeps call_ticket_v's range joins to the open work, not the history.
const viewsOpenCalls = `api_calls AS (SELECT c.* FROM main.api_calls c JOIN sessions s ON s.id = c.session_id
  WHERE s.project = ? AND s.agent IS NOT NULL AND c."at" <= ?
    AND (s.parent_session_id IS NOT NULL
      OR s.id IN (SELECT session_id FROM work WHERE ticket NOT IN (SELECT ticket FROM ended))
      OR s.id IN (SELECT session_id FROM now_work WHERE ticket NOT IN (SELECT ticket FROM ended))))`

// viewsItemTokens are each agent's tokens on each open item, every call
// call_ticket_v gives the item up to the ask's end: an item with a merged or
// closed outcome is not open.
func viewsItemTokens(ctx context.Context, db rowsDB, q spec.UsageAsk, out *spec.FleetUsage) (err error) {
	var w with
	if err := w.views("ticket_outcome_v"); err != nil {
		return err
	}
	w.raw(`ended AS (SELECT ticket FROM ticket_outcome_v WHERE ended IN ('merged', 'closed_unmerged'))`)
	w.raw(viewsOpenCalls)
	if err := w.views("call_ticket_v"); err != nil {
		return err
	}
	rows, err := db.QueryContext(ctx, w.String()+` SELECT s.agent, t.ticket,
		sum(CASE WHEN `+readCall+` THEN c.tokens_in + c.tokens_out + c.cache_write ELSE 0 END),
		sum(CASE WHEN NOT `+readCall+` THEN 1 ELSE 0 END)
		FROM call_ticket_v t JOIN api_calls c ON c.id = t.call_id JOIN sessions s ON s.id = c.session_id
		WHERE s.project = ? AND s.agent IS NOT NULL AND c."at" <= ?
		  AND t.ticket NOT IN (SELECT ticket FROM ended)
		GROUP BY s.agent, t.ticket ORDER BY s.agent, t.ticket`, q.Project, q.To.UTC(), q.Project, q.To.UTC())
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
