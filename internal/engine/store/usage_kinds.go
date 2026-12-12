//go:build cgo

package store

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"slices"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// The week's tokens by kind and the cache's share, read as kind_tokens_v
// and cache_efficiency_v answer them but from one ordered scan: the week's
// calls of the fleet's sessions, each with its tool calls, in session and
// seq order. The views' plans keep every window, hash join and
// materialized CTE alive at once, 128 to 256 MiB of DuckDB's memory on a
// week of about 100k calls, which macOS keeps after the read; a sort of
// the week's narrow rows is a fraction of that. Go keeps one call of one
// session and the totals, a few hundred rows.
//
// The rule stays the record's: TestUsageStreamAnswersAsTheViews holds this
// answer to the views' over the record's fixtures, so a change to either
// view that this read does not follow is red.

// weekCalls is the scan: the week's calls of the project's claimed
// sessions, each joined to its tool calls, a reply's once with no tool, in
// the order lead() takes them in action_cost_v.
const weekCalls = `SELECT c.session_id, c.id, c.model, c.effort, c.requested_model,
		c.tokens_in, c.tokens_out, c.cache_read, c.cache_write, a.tool, a.result_bytes
	FROM api_calls c LEFT JOIN tool_calls a ON a.api_call_id = c.id
	WHERE c."at" >= ? AND c."at" <= ?
	  AND c.session_id IN (SELECT id FROM sessions WHERE project = ? AND agent IS NOT NULL)
	ORDER BY c.session_id, c.seq, c.id`

// weekCall is one call of the scan and its tool calls.
type weekCall struct {
	session, id                    string
	model, effort, asked           sql.NullString
	in, out, cacheRead, cacheWrite sql.NullInt64
	tools                          []weekTool
}

// weekTool is one tool call: its tool and its result's bytes.
type weekTool struct {
	tool  string
	bytes sql.NullInt64
}

// kindKey is a row of the answer's kinds: tool names an unclassed tool.
type kindKey struct{ agent, kind, tool string }

// kindSum is kind_tokens_v's sums for one kindKey; the out and in sums are
// NULL, 0 in the answer, until a share that was read is added.
type kindSum struct {
	actions, inUnread int64
	out, in           float64
}

// cacheKey is a row of the answer's cache use: the agent and the calls'
// model, NULL kept apart from "".
type cacheKey struct {
	agent string
	model sql.NullString
}

// cacheSum is cache_efficiency_v's sums for one cacheKey.
type cacheSum struct {
	calls, unread    int64
	read, readAndIn  int64 // cache_read, and cache_read plus tokens_in, over the calls both were read
	asked, differing int64
}

// weekTotals are the kinds and the cache use as the scan adds them up.
type weekTotals struct {
	toolKinds map[string]string
	agents    map[string]string // a session's agent
	kinds     map[kindKey]*kindSum
	cache     map[cacheKey]*cacheSum
}

// kindsAndCache reads the week's tokens by kind and the cache's share into
// out, from the one scan, for the sessions agents names.
func kindsAndCache(ctx context.Context, db rowsDB, q spec.UsageAsk, agents map[string]string, out *spec.FleetUsage) (err error) {
	kinds, err := toolKinds(ctx, db)
	if err != nil {
		return err
	}
	t := weekTotals{toolKinds: kinds, agents: agents, kinds: map[kindKey]*kindSum{}, cache: map[cacheKey]*cacheSum{}}
	rows, err := db.QueryContext(ctx, weekCalls, q.Week.UTC(), q.To.UTC(), q.Project)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	var held *weekCall // the call whose next call is not read yet
	for rows.Next() {
		var c weekCall
		var tool sql.NullString
		var bytes sql.NullInt64
		if err := rows.Scan(&c.session, &c.id, &c.model, &c.effort, &c.asked,
			&c.in, &c.out, &c.cacheRead, &c.cacheWrite, &tool, &bytes); err != nil {
			return err
		}
		if held != nil && held.id == c.id {
			held.tools = append(held.tools, weekTool{tool.String, bytes})
			continue
		}
		if tool.Valid {
			c.tools = []weekTool{{tool.String, bytes}}
		}
		if held != nil {
			if held.session == c.session {
				t.add(held, &c)
			} else {
				t.add(held, nil)
			}
		}
		held = &c
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if held != nil {
		t.add(held, nil)
	}
	out.Kinds, out.Cache = t.kindRows(), t.cacheRows()
	return nil
}

// toolKinds is tool_kinds: each classed tool's kind.
func toolKinds(ctx context.Context, db rowsDB) (_ map[string]string, err error) {
	rows, err := db.QueryContext(ctx, `SELECT tool, kind FROM tool_kinds`)
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	out := map[string]string{}
	for rows.Next() {
		var tool, kind string
		if err := rows.Scan(&tool, &kind); err != nil {
			return nil, err
		}
		out[tool] = kind
	}
	return out, rows.Err()
}

// add counts c, whose next call in its session is next, nil for its
// session's last: action_cost_v's shares of c's output and of next's fresh
// input over c's tool calls, or a reply's whole, and c in its cache row.
func (t *weekTotals) add(c, next *weekCall) {
	agent := t.agents[c.session]
	t.addCache(agent, c)
	// nextIn is the next call's fresh input: unread where its tokens_in or
	// cache_write is, and 0 for a session's last call.
	nextIn, nextRead := 0.0, true
	if next != nil {
		nextRead = next.in.Valid && next.cacheWrite.Valid
		nextIn = float64(next.in.Int64 + next.cacheWrite.Int64)
	}
	if len(c.tools) == 0 {
		t.addShare(kindKey{agent, "reply", ""}, float64(c.out.Int64), c.out.Valid, nextIn, nextRead)
		return
	}
	n := float64(len(c.tools))
	var callBytes int64
	for _, a := range c.tools {
		callBytes += a.bytes.Int64
	}
	for _, a := range c.tools {
		in := nextIn / n
		if next == nil {
			in = 0
		} else if callBytes > 0 {
			in = nextIn * float64(a.bytes.Int64) / float64(callBytes)
		}
		key := kindKey{agent, "unclassed", a.tool}
		if kind, ok := t.toolKinds[a.tool]; ok {
			key = kindKey{agent, kind, ""}
		}
		t.addShare(key, float64(c.out.Int64)/n, c.out.Valid, in, nextRead)
	}
}

// addShare adds one action's out and in shares to key's sums; a share that
// was not read adds nothing, and an in share that was not read is counted.
func (t *weekTotals) addShare(key kindKey, out float64, outRead bool, in float64, inRead bool) {
	s := t.kinds[key]
	if s == nil {
		s = &kindSum{}
		t.kinds[key] = s
	}
	s.actions++
	if outRead {
		s.out += out
	}
	if inRead {
		s.in += in
	} else {
		s.inUnread++
	}
}

// addCache adds c to its agent's and model's cache row.
func (t *weekTotals) addCache(agent string, c *weekCall) {
	key := cacheKey{agent, c.model}
	s := t.cache[key]
	if s == nil {
		s = &cacheSum{}
		t.cache[key] = s
	}
	s.calls++
	if c.in.Valid && c.cacheRead.Valid {
		s.read += c.cacheRead.Int64
		s.readAndIn += c.cacheRead.Int64 + c.in.Int64
	} else {
		s.unread++
	}
	if c.asked.Valid {
		s.asked++
		if !c.model.Valid || c.model.String != c.asked.String {
			s.differing++
		}
	}
}

// kindRows are the kinds in the answer's order: agent, kind, tool.
func (t *weekTotals) kindRows() []spec.KindTokens {
	out := make([]spec.KindTokens, 0, len(t.kinds))
	for k, s := range t.kinds {
		out = append(out, spec.KindTokens{Agent: k.agent, Kind: k.kind, Tool: k.tool,
			Actions: s.actions, Out: s.out, In: s.in, InUnread: s.inUnread})
	}
	slices.SortFunc(out, func(a, b spec.KindTokens) int {
		return cmp.Or(cmp.Compare(a.Agent, b.Agent), cmp.Compare(a.Kind, b.Kind), cmp.Compare(a.Tool, b.Tool))
	})
	return out
}

// cacheRows are the cache use in the answer's order: agent, model.
func (t *weekTotals) cacheRows() []spec.CacheUse {
	out := make([]spec.CacheUse, 0, len(t.cache))
	for k, s := range t.cache {
		c := spec.CacheUse{Agent: k.agent, Model: k.model.String, Calls: s.calls, UnreadCalls: s.unread}
		if s.readAndIn > 0 {
			e := float64(s.read) / float64(s.readAndIn)
			c.Efficiency = &e
		}
		if s.asked > 0 {
			d := s.differing > 0
			c.ModelDiffers = &d
		}
		out = append(out, c)
	}
	slices.SortFunc(out, func(a, b spec.CacheUse) int {
		return cmp.Or(cmp.Compare(a.Agent, b.Agent), cmp.Compare(a.Model, b.Model))
	})
	return out
}
