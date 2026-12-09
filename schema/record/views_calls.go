package record

// The views that price a call and share a call's tokens over its actions,
// over api_calls and tool_calls, returning the columns today's index's
// views of the same names return, so their readers do not change. Cost is
// computed when a view is read, so a new price rewrites no history.
//
// A call's day is its at divided by the milliseconds of a day; a price's is
// its from_day, YYYY-MM-DD, counted in days from 1970-01-01 with integer
// arithmetic, since the subset has no date function (lint.go). The count
// takes the year from March, so February's last day, the 28th or the 29th,
// ends the year before.
//
// A call with no price on its day is priced 0 with a NULL cost, never 0. A
// call whose tokens or cache tiers were not read has a NULL cost too: the
// tiers are cache_write's two halves, read from native.

// priceDays is prices with from_epoch_day, the day each price holds from, in days since
// 1970-01-01: y, m and d are from_day's year, month and day, ya and ma the
// year and month counted from March.
const priceDays = `ymd AS (SELECT p.*, CAST(substr(p.from_day, 1, 4) AS INTEGER) AS y,
                    CAST(substr(p.from_day, 6, 2) AS INTEGER) AS m, CAST(substr(p.from_day, 9, 2) AS INTEGER) AS d
               FROM prices p),
     mar AS (SELECT ymd.*, y - CASE WHEN m <= 2 THEN 1 ELSE 0 END AS ya, CASE WHEN m <= 2 THEN m + 9 ELSE m - 3 END AS ma FROM ymd),
     pd  AS (SELECT mar.*, 365 * ya + ya / 4 - ya / 100 + ya / 400 + (153 * ma + 2) / 5 + d - 1 - 719468 AS from_epoch_day FROM mar)`

// dayMs is the milliseconds of a day.
const dayMs = "86400000"

// init registers call_cost_v and action_cost_v, as views.go asks of each
// view's file.
//
//nolint:gochecknoinits,goconst // views.go's rule; table and column names, not magic values
func init() {
	RegisterView(View{
		Name: "call_cost_v",
		Note: "each call's cost at the price in force on its day; priced 0 is reported, never summed as free",
		SQL: `WITH tiers AS (SELECT id, model, "at", tokens_in, tokens_out, cache_read,
                      {jsonint:native:cache_5m} AS cache_5m, {jsonint:native:cache_1h} AS cache_1h,
                      coalesce({jsonint:native:web_searches}, 0) AS web_searches
                 FROM api_calls),
     ` + priceDays + `
SELECT c.id AS call_id, c.model, c."at", CASE WHEN p.from_day IS NULL THEN 0 ELSE 1 END AS priced, p.currency,
       (c.tokens_in * p.per_mtok_in + c.tokens_out * p.per_mtok_out + c.cache_read * p.per_mtok_cache_read
        + c.cache_5m * p.per_mtok_cache_5m + c.cache_1h * p.per_mtok_cache_1h) / 1e6
        + c.web_searches * coalesce(p.per_search, 0) AS cost
  FROM tiers c LEFT JOIN pd p ON p.model = c.model
   AND p.from_epoch_day = (SELECT max(from_epoch_day) FROM pd WHERE model = c.model AND from_epoch_day <= {ms:c.at} / ` + dayMs + `)`,
		Reads:   []string{"api_calls", "prices"},
		Returns: []string{"call_id", "model", "at", "priced", "currency", "cost"},
	})
	// The apportionment rule, in tokens. out: the call's output, split
	// evenly over its actions. in: the next call's fresh input, what this
	// call's results added to the context, split by result_bytes. cache_read
	// is the rent of carrying the context and is charged to the session,
	// never to one action. A call that is its session's last has no next
	// input, 0; a next call whose tokens_in or cache_write was not read
	// leaves in_share NULL, unread and never 0.
	RegisterView(View{
		Name: "action_cost_v",
		Note: "each action's share of its call's output and of the next call's fresh input, in tokens",
		SQL: `WITH nxt AS (SELECT id, session_id, tokens_out,
                    lead(id) OVER (PARTITION BY session_id ORDER BY seq) AS next_id,
                    lead(tokens_in + cache_write) OVER (PARTITION BY session_id ORDER BY seq) AS next_in
               FROM api_calls),
     sh  AS (SELECT a.id AS action_id, a.api_call_id AS call_id, a.tool,
                    coalesce(k.kind, CASE WHEN a.tool LIKE 'mcp__%' THEN 'mcp' ELSE 'other' END) AS kind,
                    a.result_bytes,
                    sum(coalesce(a.result_bytes, 0)) OVER (PARTITION BY a.api_call_id) AS call_bytes,
                    count(*) OVER (PARTITION BY a.api_call_id) AS call_actions
               FROM tool_calls a LEFT JOIN tool_kinds k ON k.tool = a.tool)
SELECT sh.action_id, sh.call_id, n.session_id, sh.kind, sh.tool,
       1.0 * n.tokens_out / sh.call_actions AS out_share,
       CASE WHEN n.next_id IS NULL THEN 0.0
            WHEN sh.call_bytes > 0 THEN 1.0 * n.next_in * coalesce(sh.result_bytes, 0) / sh.call_bytes
            ELSE 1.0 * n.next_in / sh.call_actions END AS in_share
  FROM sh JOIN nxt n ON n.id = sh.call_id`,
		Reads:   []string{"tool_calls", "api_calls", "tool_kinds"},
		Returns: []string{"action_id", "call_id", "session_id", "kind", "tool", "out_share", "in_share"},
	})
}
