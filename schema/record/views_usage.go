package record

// The views skein usage reads beside a day's and a week's tokens: where an
// agent's tokens go by the kind of action that spent them, and how much of
// its input the cache served, by model.
//
// A count that was not read stays unread: a call whose tokens_in or
// cache_read is NULL is counted as unread, never as 0, and a model the call
// asked for that the runtime did not record says nothing about a swap.

// init registers kind_tokens_v and cache_efficiency_v, as views.go asks of
// each view's file.
//
//nolint:gochecknoinits,goconst // views.go's rule; table and column names, not magic values
func init() {
	// The kinds are action_cost_v's shares, so a call's tokens are split over
	// its actions by the same rule; a call that made no tool call is a reply
	// and keeps its own output and the next call's fresh input: 0 for a
	// session's last call, NULL where the next call's input was not read,
	// as action_cost_v leaves an action's share. in_tokens sums the shares
	// that were read and in_unread counts those that were not. The kind is
	// tool_kinds' class of the tool; a tool the seed does not class is
	// unclassed, named in tool, which is NULL for every classed kind. Each
	// row is one model and effort, the call's own, NULL where the call did
	// not record it; a read that wants a kind whole sums over the two.
	RegisterView(View{
		Name: "kind_tokens_v",
		Note: "an agent's tokens by the kind of action that spent them, and the model and effort of the calls: tool_kinds' class, reply for a call with no tool call, unclassed with the tool's name",
		SQL: `WITH acts AS (SELECT c.session_id, CASE WHEN k.tool IS NULL THEN 'unclassed' ELSE k.kind END AS kind,
                     CASE WHEN k.tool IS NULL THEN c.tool END AS tool, m.model, m.effort, c.out_share, c.in_share
                FROM action_cost_v c JOIN api_calls m ON m.id = c.call_id LEFT JOIN tool_kinds k ON k.tool = c.tool),
     nxt  AS (SELECT id, session_id, model, effort, tokens_out,
                     lead(id) OVER (PARTITION BY session_id ORDER BY seq) AS next_id,
                     lead(tokens_in + cache_write) OVER (PARTITION BY session_id ORDER BY seq) AS next_in
                FROM api_calls),
     replies AS (SELECT n.session_id, 'reply' AS kind, CAST(NULL AS TEXT) AS tool, n.model, n.effort, 1.0 * n.tokens_out AS out_share,
                        CASE WHEN n.next_id IS NULL THEN 0.0 ELSE 1.0 * n.next_in END AS in_share
                   FROM nxt n
                  WHERE NOT EXISTS (SELECT 1 FROM tool_calls a WHERE a.api_call_id = n.id)),
     shares AS (SELECT * FROM acts UNION ALL SELECT * FROM replies)
SELECT s.project, s.agent, sh.kind, sh.tool, sh.model, sh.effort, count(*) AS actions,
       sum(sh.out_share) AS out_tokens, sum(sh.in_share) AS in_tokens,
       sum(CASE WHEN sh.in_share IS NULL THEN 1 ELSE 0 END) AS in_unread
  FROM shares sh JOIN sessions s ON s.id = sh.session_id
 GROUP BY s.project, s.agent, sh.kind, sh.tool, sh.model, sh.effort`,
		Reads:   []string{"action_cost_v", "tool_kinds", "api_calls", "tool_calls", "sessions"},
		Returns: []string{"project", "agent", "kind", "tool", "model", "effort", "actions", "out_tokens", "in_tokens", "in_unread"},
	})
	// Efficiency is cache_read over cache_read plus tokens_in, over the calls
	// whose two counts were both read. model_differs is 1 where a call asked
	// for a model the runtime answered with another, 0 where every call that
	// recorded its ask got it, and NULL where none recorded one.
	RegisterView(View{
		Name: "cache_efficiency_v",
		Note: "each agent's and model's share of input the cache served, and whether a call was answered by another model than it asked for",
		SQL: `SELECT s.project, s.agent, c.model, count(*) AS calls,
       sum(CASE WHEN c.tokens_in IS NULL OR c.cache_read IS NULL THEN 1 ELSE 0 END) AS unread_calls,
       sum(CASE WHEN c.tokens_in IS NULL OR c.cache_read IS NULL THEN NULL ELSE c.cache_read END) AS cache_read,
       sum(CASE WHEN c.tokens_in IS NULL OR c.cache_read IS NULL THEN NULL ELSE c.tokens_in END) AS tokens_in,
       CASE WHEN sum(CASE WHEN c.tokens_in IS NULL OR c.cache_read IS NULL THEN 0 ELSE c.cache_read + c.tokens_in END) > 0
            THEN 1.0 * sum(CASE WHEN c.tokens_in IS NULL OR c.cache_read IS NULL THEN 0 ELSE c.cache_read END)
                 / sum(CASE WHEN c.tokens_in IS NULL OR c.cache_read IS NULL THEN 0 ELSE c.cache_read + c.tokens_in END) END AS efficiency,
       sum(CASE WHEN c.requested_model IS NOT NULL AND c.requested_model IS DISTINCT FROM c.model THEN 1 ELSE 0 END) AS calls_differing,
       CASE WHEN sum(CASE WHEN c.requested_model IS NULL THEN 0 ELSE 1 END) = 0 THEN NULL
            WHEN sum(CASE WHEN c.requested_model IS NOT NULL AND c.requested_model IS DISTINCT FROM c.model THEN 1 ELSE 0 END) > 0 THEN 1
            ELSE 0 END AS model_differs
  FROM api_calls c JOIN sessions s ON s.id = c.session_id
 GROUP BY s.project, s.agent, c.model`,
		Reads:   []string{"api_calls", "sessions"},
		Returns: []string{"project", "agent", "model", "calls", "unread_calls", "cache_read", "tokens_in", "efficiency", "calls_differing", "model_differs"},
	})
}
