package record

import "fmt"

// The ticket views: each session and each call gets its ticket from the
// work rows by precedence, dispatch, pr-link, branch, then now-line, and
// is never guessed: no row is no ticket. They return the columns today's
// index's views of the same names return, so their readers do not change,
// and calls_v, the wide view every question starts from, is registered
// here after call_ticket_v, which it reads.
//
// Each keeps to the subset (lint.go): no scalar max or min of two values,
// no bare column beside an aggregate, no ON on a CROSS JOIN, and a name on
// every subquery in a FROM, so PostgreSQL reads each as SQLite does.

// precedence is a work row's rank by how it was found, lowest first.
const precedence = `CASE %s.how WHEN 'dispatch' THEN 0 WHEN 'pr-link' THEN 1 WHEN 'branch' THEN 2 ELSE 3 END`

// rank is precedence for the work rows named alias.
func rank(alias string) string { return fmt.Sprintf(precedence, alias) }

// atUTC is at_utc, a call's at as YYYY-MM-DD HH:MM:SS in UTC, from the
// columns civil adds: the subset has no date function. Each sum is in
// brackets, as SQLite binds || tighter than / and %, and PostgreSQL looser.
const atUTC = `x.yy || '-' || ` + `CASE WHEN x.mm < 10 THEN '0' ELSE '' END || x.mm || '-' || ` +
	`CASE WHEN x.dd < 10 THEN '0' ELSE '' END || x.dd || ' ' || ` +
	`CASE WHEN x.secs / 3600 < 10 THEN '0' ELSE '' END || (x.secs / 3600) || ':' || ` +
	`CASE WHEN x.secs % 3600 / 60 < 10 THEN '0' ELSE '' END || (x.secs % 3600 / 60) || ':' || ` +
	`CASE WHEN x.secs % 60 < 10 THEN '0' ELSE '' END || (x.secs % 60)`

// civil is api_calls with today's calls' columns, the cache tiers and the
// rest of what moved into native read back out, and each call's day as
// year, month and day (yy, mm, dd) and its second of the day (secs): days
// since 1970-01-01 turned into a date with integer arithmetic, the year
// counted from March so that a leap day needs no case of its own.
const civil = `c AS (SELECT id, session_id, seq, step_id AS prompt_id, "at", model, requested_model, effort,
                {json:native:service_tier} AS service_tier, {json:native:speed} AS speed,
                coalesce({jsonbool:native:sidechain}, 0) AS sidechain, {json:native:branch} AS branch,
                stop_reason, duration_ms, tokens_in, tokens_out, reasoning_out AS thinking_out, cache_read,
                {jsonint:native:cache_5m} AS cache_5m, {jsonint:native:cache_1h} AS cache_1h,
                coalesce({jsonint:native:web_searches}, 0) AS web_searches, source_id, at_offset
           FROM api_calls),
     days     AS (SELECT c.*, {ms:at} / 86400000 + 719468 AS z, {ms:at} / 1000 % 86400 AS secs FROM c),
     eras     AS (SELECT days.*, z / 146097 AS era, z - z / 146097 * 146097 AS doe FROM days),
     years    AS (SELECT eras.*, (doe - doe / 1460 + doe / 36524 - doe / 146096) / 365 AS yoe FROM eras),
     yeardays AS (SELECT years.*, doe - (365 * yoe + yoe / 4 - yoe / 100) AS doy FROM years),
     months   AS (SELECT yeardays.*, (5 * doy + 2) / 153 AS mp FROM yeardays),
     civil    AS (SELECT months.*, doy - (153 * mp + 2) / 5 + 1 AS dd, CASE WHEN mp < 10 THEN mp + 3 ELSE mp - 9 END AS mm,
                         yoe + era * 400 + CASE WHEN mp < 10 THEN 0 ELSE 1 END AS yy FROM months)`

// init registers the ticket views and calls_v, as views.go asks of each
// view's file, each after what it reads.
//
//nolint:gochecknoinits,goconst,funlen // views.go's rule; table and column names, not magic values; one view a call
func init() {
	// An agent's NOW line is the work of each of its sessions running from
	// the line to the next, a session running to its end or to the agent's
	// next start. A session that names no agent has none: never guessed.
	RegisterView(View{
		Name: "now_work_v",
		Note: "the work each NOW line puts on its agent's sessions; now_work holds its rows",
		SQL: `WITH stints AS (
  SELECT id, project, agent, started_at,
         coalesce(ended_at, lead(started_at) OVER (PARTITION BY project, agent ORDER BY started_at)) AS ended_at
    FROM sessions WHERE agent IS NOT NULL AND kind = 'main'),
lines AS (
  SELECT project, agent, "at", ticket, source_id, at_offset,
         lead("at") OVER (PARTITION BY project, agent ORDER BY "at", at_offset) AS next_at
    FROM now_lines)
SELECT r.id AS session_id, r.project, r.agent, CASE WHEN l."at" > r.started_at THEN l."at" ELSE r.started_at END AS from_at,
       CASE WHEN l.next_at IS NULL THEN r.ended_at WHEN r.ended_at IS NULL THEN l.next_at
            WHEN l.next_at < r.ended_at THEN l.next_at ELSE r.ended_at END AS to_at,
       l.ticket, l.source_id, l.at_offset
  FROM lines l JOIN stints r ON r.project = l.project AND r.agent = l.agent
   AND (r.ended_at IS NULL OR l."at" < r.ended_at) AND (l.next_at IS NULL OR l.next_at > r.started_at)
 WHERE l.ticket IS NOT NULL`,
		Reads:   []string{"sessions", "now_lines"},
		Returns: []string{"session_id", "project", "agent", "from_at", "to_at", "ticket", "source_id", "at_offset"},
	})
	RegisterView(View{
		Name: "work_all_v",
		Note: "every work row, the work table's and the NOW lines'",
		SQL: `SELECT session_id, how, from_at, to_at, ticket, source_id, at_offset FROM work
UNION ALL
SELECT session_id, 'now-line', from_at, to_at, ticket, source_id, at_offset FROM now_work`,
		Reads:   []string{"work", "now_work"},
		Returns: []string{"session_id", "how", "from_at", "to_at", "ticket", "source_id", "at_offset"},
	})
	RegisterView(View{
		Name: "work_v",
		Note: "one ticket per session over time, by precedence; no row is unattributed, never guessed",
		SQL: `SELECT session_id, from_at, to_at, ticket, how FROM (
  SELECT w.*, row_number() OVER (PARTITION BY session_id, from_at ORDER BY ` + rank("w") + `) AS rn
  FROM work_all_v w) ranked WHERE rn = 1`,
		Reads:   []string{"work_all_v"},
		Returns: []string{"session_id", "from_at", "to_at", "ticket", "how"},
	})
	// A subagent's ticket is its parent's at the moment it was spawned, up
	// four levels: the nearest level that has one, and there the best work
	// row open, as call_ticket_v's.
	RegisterView(View{
		Name: "subagent_ticket_v",
		Note: "a subagent's ticket, its parent's when it was spawned, up four levels",
		SQL: `WITH RECURSIVE up (session_id, via, "at", depth) AS (
  SELECT s.id, s.parent_session_id, coalesce(pa."at", s.started_at), 1
    FROM sessions s LEFT JOIN tool_calls pa ON pa.spawned_session_id = s.id
   WHERE s.parent_session_id IS NOT NULL
  UNION ALL
  SELECT u.session_id, p.parent_session_id, coalesce(pa."at", p.started_at), u.depth + 1
    FROM up u JOIN sessions p ON p.id = u.via LEFT JOIN tool_calls pa ON pa.spawned_session_id = p.id
   WHERE p.parent_session_id IS NOT NULL AND u.depth < 4),
opened (session_id, ticket, how, depth, from_at) AS (
  SELECT u.session_id, w.ticket, w.how, u.depth, w.from_at
    FROM up u JOIN work w ON w.session_id = u.via AND u."at" >= w.from_at AND (w.to_at IS NULL OR u."at" < w.to_at)
  UNION ALL
  SELECT u.session_id, n.ticket, 'now-line', u.depth, n.from_at
    FROM up u JOIN now_work n ON n.session_id = u.via AND u."at" >= n.from_at AND (n.to_at IS NULL OR u."at" < n.to_at))
SELECT session_id, ticket, how, depth FROM (
  SELECT o.*, row_number() OVER (PARTITION BY o.session_id ORDER BY o.depth, ` + rank("o") + `, o.from_at DESC) AS rn
    FROM opened o) ranked
 WHERE rn = 1`,
		Reads:   []string{"sessions", "tool_calls", "work", "now_work"},
		Returns: []string{"session_id", "ticket", "how", "depth"},
	})
	// A call's ticket is the best of its session's work rows open at the
	// call's time, by precedence and then the newest, else its spawn's: one
	// row a call, so calls_v counts each call once.
	RegisterView(View{
		Name: "call_ticket_v",
		Note: "a call's one ticket: the best work row open at its time, else its spawn's",
		SQL: `SELECT c.id AS call_id, w.ticket, w.how, 0 AS depth
  FROM work_all_v w JOIN api_calls c ON c.session_id = w.session_id AND c."at" >= w.from_at AND (w.to_at IS NULL OR c."at" < w.to_at)
 WHERE NOT EXISTS (
   SELECT 1 FROM work x
    WHERE x.session_id = w.session_id AND c."at" >= x.from_at AND (x.to_at IS NULL OR c."at" < x.to_at)
      AND (` + rank("x") + `, -{ms:x.from_at}, x.source_id, x.at_offset)
        < (` + rank("w") + `, -{ms:w.from_at}, w.source_id, w.at_offset))
   AND NOT EXISTS (
   SELECT 1 FROM now_work x
    WHERE x.session_id = w.session_id AND c."at" >= x.from_at AND (x.to_at IS NULL OR c."at" < x.to_at)
      AND (3, -{ms:x.from_at}, x.source_id, x.at_offset)
        < (` + rank("w") + `, -{ms:w.from_at}, w.source_id, w.at_offset))
UNION ALL
SELECT c.id, st.ticket, st.how, st.depth
  FROM subagent_ticket_v st JOIN api_calls c ON c.session_id = st.session_id
 WHERE NOT EXISTS (SELECT 1 FROM work x WHERE x.session_id = st.session_id)
   AND NOT EXISTS (SELECT 1 FROM now_work x WHERE x.session_id = st.session_id)`,
		Reads:   []string{"work_all_v", "api_calls", "work", "now_work", "subagent_ticket_v"},
		Returns: []string{"call_id", "ticket", "how", "depth"},
	})
	// How a ticket ended: its latest outcome, and on a tie of times the
	// first by kind and then ref.
	RegisterView(View{
		Name: "ticket_outcome_v",
		Note: "each ticket's latest outcome",
		SQL: `SELECT ticket, kind AS ended, ref, "at" AS ended_at FROM (
  SELECT o.*, row_number() OVER (PARTITION BY ticket ORDER BY "at" DESC, kind, ref) AS rn FROM outcomes o) ranked
 WHERE rn = 1`,
		Reads:   []string{"outcomes"},
		Returns: []string{"ticket", "ended", "ref", "ended_at"},
	})
	RegisterView(View{
		Name: "calls_v",
		Note: "the wide view every question starts from: a call, its session, agent, ticket and cost",
		SQL: `WITH ` + civil + `
SELECT x.id, x.session_id, x.seq, x.prompt_id, x."at", x.model, x.requested_model, x.effort, x.service_tier, x.speed,
       x.sidechain, x.branch, x.stop_reason, x.duration_ms, x.tokens_in, x.tokens_out, x.thinking_out, x.cache_read,
       x.cache_5m, x.cache_1h, x.web_searches, x.source_id, x.at_offset,
       ` + atUTC + ` AS at_utc,
       x.tokens_in + x.cache_read + x.cache_5m + x.cache_1h AS context,
       s.kind AS session_kind, s.project, s.agent, s.parent_session_id, s.machine,
       CASE WHEN s.agent IS NULL THEN 'person' ELSE 'fleet' END AS owner,
       ag.kind AS agent_kind, ag.team, ag.model AS configured_model, ag.account,
       t.ticket, t.how AS ticket_how, k.cost, k.priced, k.currency
  FROM civil x JOIN sessions s ON s.id = x.session_id
  LEFT JOIN agent_versions ag ON ag.machine = s.machine AND ag.project = s.project AND ag.agent = s.agent
                             AND x."at" >= ag.from_at AND (ag.to_at IS NULL OR x."at" < ag.to_at)
  LEFT JOIN call_ticket_v t ON t.call_id = x.id
  LEFT JOIN call_cost_v   k ON k.call_id = x.id`,
		Reads: []string{"api_calls", "sessions", "agent_versions", "call_ticket_v", "call_cost_v"},
		Returns: []string{"id", "session_id", "seq", "prompt_id", "at", "model", "requested_model", "effort",
			"service_tier", "speed", "sidechain", "branch", "stop_reason", "duration_ms", "tokens_in", "tokens_out",
			"thinking_out", "cache_read", "cache_5m", "cache_1h", "web_searches", "source_id", "at_offset", "at_utc",
			"context", "session_kind", "project", "agent", "parent_session_id", "machine", "owner", "agent_kind",
			"team", "configured_model", "account", "ticket", "ticket_how", "cost", "priced", "currency"},
	})
}
