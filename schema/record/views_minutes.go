package record

// minutes, one session's minute of one model, computed when it is read
// from the calls, the actions, the turns and the compactions it sums: a
// stored rollup is not kept (the data model's DuckDB section, "no stored
// summaries"). It is the rule today's index holds its minutes table equal
// to (minutes_v): an action's model is its call's; a turn and a compaction
// have none and sit on the row with model '', so a sum over models counts
// each once. A minute is its start, in milliseconds. engine_tokens and
// team_tokens, skein's own and a team's share of the minute, are 0 until a
// feeder fills them.

// minutesSQL is the minutes view's SELECT.
const minutesSQL = `WITH c AS (SELECT session_id, {ms:at} / 60000 * 60000 AS minute_at, coalesce(model, '') AS model,
                  sum(coalesce(tokens_in, 0)) AS tokens_in, sum(coalesce(tokens_out, 0)) AS tokens_out,
                  sum(coalesce(reasoning_out, 0)) AS thinking, sum(coalesce(cache_read, 0)) AS cache_read,
                  sum(coalesce(cache_write, 0)) AS cache_write, count(*) AS calls,
                  max(coalesce(tokens_in, 0) + coalesce(cache_read, 0) + coalesce(cache_write, 0)) AS context_max
             FROM api_calls GROUP BY session_id, {ms:at} / 60000, coalesce(model, '')),
     a AS (SELECT t.session_id, {ms:t.at} / 60000 * 60000 AS minute_at, coalesce(k.model, '') AS model, count(*) AS actions,
                  sum(CASE WHEN NOT t.ok THEN 1 ELSE 0 END) AS errors
             FROM tool_calls t JOIN api_calls k ON k.id = t.api_call_id
            GROUP BY t.session_id, {ms:t.at} / 60000, coalesce(k.model, '')),
     p AS (SELECT session_id, {ms:started_at} / 60000 * 60000 AS minute_at, '' AS model, count(*) AS prompts
             FROM steps GROUP BY session_id, {ms:started_at} / 60000),
     x AS (SELECT session_id, {ms:at} / 60000 * 60000 AS minute_at, '' AS model, count(*) AS compactions
             FROM compactions GROUP BY session_id, {ms:at} / 60000),
     u AS (SELECT session_id, minute_at, model FROM c UNION ALL SELECT session_id, minute_at, model FROM a
           UNION ALL SELECT session_id, minute_at, model FROM p UNION ALL SELECT session_id, minute_at, model FROM x),
     keys AS (SELECT session_id, minute_at, model FROM u GROUP BY session_id, minute_at, model)
SELECT keys.session_id, keys.minute_at, keys.model,
       coalesce(c.tokens_in, 0) AS tokens_in, coalesce(c.tokens_out, 0) AS tokens_out, coalesce(c.thinking, 0) AS thinking,
       coalesce(c.cache_read, 0) AS cache_read, coalesce(c.cache_write, 0) AS cache_write,
       coalesce(p.prompts, 0) AS prompts, coalesce(c.calls, 0) AS calls, coalesce(a.actions, 0) AS actions,
       coalesce(a.errors, 0) AS errors, coalesce(x.compactions, 0) AS compactions, coalesce(c.context_max, 0) AS context_max,
       0 AS engine_tokens, 0 AS team_tokens
  FROM keys
  LEFT JOIN c ON c.session_id = keys.session_id AND c.minute_at = keys.minute_at AND c.model = keys.model
  LEFT JOIN a ON a.session_id = keys.session_id AND a.minute_at = keys.minute_at AND a.model = keys.model
  LEFT JOIN p ON p.session_id = keys.session_id AND p.minute_at = keys.minute_at AND p.model = keys.model
  LEFT JOIN x ON x.session_id = keys.session_id AND x.minute_at = keys.minute_at AND x.model = keys.model`

// init registers minutes, as views.go asks of each view's file.
//
//nolint:gochecknoinits,goconst // views.go's rule; column names, not magic values
func init() {
	RegisterView(View{
		Name:  "minutes",
		Note:  "one session's minute of one model, summed when read; held equal to today's minutes_v",
		SQL:   minutesSQL,
		Reads: []string{"api_calls", "tool_calls", "steps", "compactions"},
		Returns: []string{"session_id", "minute_at", "model", "tokens_in", "tokens_out", "thinking", "cache_read",
			"cache_write", "prompts", "calls", "actions", "errors", "compactions", "context_max", "engine_tokens", "team_tokens"},
	})
}
