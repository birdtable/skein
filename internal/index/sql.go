package index

import (
	"fmt"
	"strings"
)

// Every statement the index runs is here, so the
// schema, the views and the reads can be held by one golden test and one
// query-plan test. The tables, views and statements are the index
// design's word for word, and where one differs a test says why.

// The schema's version, major*1000 + minor, and the
// application_id that marks a file as skein's: 'skn1'.
const (
	Major         = 2
	Minor         = 7
	schemaVersion = Major*1000 + Minor
	applicationID = 0x736b6e31
)

// tables are the design's tables and their indexes.
const tables = `
CREATE TABLE meta (key TEXT PRIMARY KEY, value TEXT NOT NULL) STRICT;
-- schema, machine, units ("every *_at is Unix milliseconds UTC; from_day is YYYY-MM-DD"),
-- readme (what is redacted, that no text is here), built_by, built_at, prices_file, prices_read_at

-- Every file the index reads: a transcript, a spool day, runs.jsonl, a run log.
CREATE TABLE sources (
  id            INTEGER PRIMARY KEY,
  machine       TEXT    NOT NULL,
  kind          TEXT    NOT NULL CHECK (kind IN ('transcript', 'spool', 'runs', 'runlog')),
  dev           INTEGER NOT NULL,
  ino           INTEGER NOT NULL,
  head_len      INTEGER NOT NULL CHECK (head_len BETWEEN 0 AND 1024),
  head_sum      BLOB    NOT NULL,      -- sha256 of the first head_len bytes; refreshed while head_len < 1024
  path          TEXT    NOT NULL,      -- where it was last seen; not its identity
  "offset"      INTEGER NOT NULL DEFAULT 0 CHECK ("offset" >= 0),
  size          INTEGER NOT NULL DEFAULT 0,
  first_read_at INTEGER NOT NULL CHECK (first_read_at BETWEEN 1000000000000 AND 100000000000000),
  last_read_at  INTEGER NOT NULL,
  gone_at       INTEGER                -- Claude swept it, or its inode was reused; the row stays
) STRICT;
CREATE UNIQUE INDEX sources_live ON sources (machine, dev, ino) WHERE gone_at IS NULL;

-- How to resume a parse. Continuation state only (D8): never steps, messages or minutes.
CREATE TABLE checkpoints (
  source_id INTEGER PRIMARY KEY REFERENCES sources (id) ON DELETE CASCADE,
  format    INTEGER NOT NULL,          -- transcript.CheckpointVersion; another is ignored
  state     BLOB    NOT NULL CHECK (length(state) <= 262144),
  state_sum BLOB    NOT NULL           -- saved only when it changed
) STRICT;

-- One per Claude session. A subagent has no session id of its own: it carries its parent's
-- sessionId and an agentId, so its row's id is the agentId and its kind says so.
CREATE TABLE sessions (
  id                TEXT PRIMARY KEY,  -- sessionId, or a subagent's agentId
  machine           TEXT    NOT NULL,
  kind              TEXT    NOT NULL CHECK (kind IN ('main', 'subagent')),
  source_id         INTEGER NOT NULL REFERENCES sources (id),
  project           TEXT,              -- the roster's path (G-025)
  agent             TEXT,              -- roster name; NULL: not skein's (a person's own session)
  parent_session_id TEXT REFERENCES sessions (id) DEFERRABLE INITIALLY DEFERRED,
  started_at        INTEGER NOT NULL CHECK (started_at BETWEEN 1000000000000 AND 100000000000000),
  ended_at          INTEGER CHECK (ended_at IS NULL OR ended_at >= started_at),
  "end"             TEXT CHECK ("end" IS NULL OR "end" IN ('stood_down', 'closed', 'killed', 'crashed')),
  exit              INTEGER,           -- from the ledger, when skein closed it
  CHECK ((kind = 'subagent') = (parent_session_id IS NOT NULL))
) STRICT;
CREATE INDEX sessions_by_project ON sessions (project, agent);
CREATE INDEX sessions_by_parent  ON sessions (parent_session_id) WHERE parent_session_id IS NOT NULL;

-- Claude's own totals per session and model, from its cost-state line: the reconciliation
-- target. sum(calls) must equal it, and call_cost_v must land within rounding of cost_usd (R10).
CREATE TABLE session_totals (
  session_id   TEXT    NOT NULL REFERENCES sessions (id) DEFERRABLE INITIALLY DEFERRED,
  model        TEXT    NOT NULL,
  tokens_in    INTEGER NOT NULL, tokens_out INTEGER NOT NULL, thinking INTEGER NOT NULL,
  cache_read   INTEGER NOT NULL, cache_write INTEGER NOT NULL, web_searches INTEGER NOT NULL,
  cost_usd     REAL,
  lines_added  INTEGER, lines_removed INTEGER,
  api_ms       INTEGER, api_ms_no_retry INTEGER, tool_ms INTEGER,
  at           INTEGER NOT NULL,      -- the line's time; the newest wins
  source_id    INTEGER NOT NULL REFERENCES sources (id), at_offset INTEGER NOT NULL,
  PRIMARY KEY (session_id, model)
) STRICT, WITHOUT ROWID;

-- What set the work going. origin is Claude's turnOrigin, verbatim.
CREATE TABLE prompts (
  id              TEXT PRIMARY KEY,   -- Claude's promptId
  session_id      TEXT    NOT NULL REFERENCES sessions (id) DEFERRABLE INITIALLY DEFERRED,
  at              INTEGER NOT NULL CHECK (at BETWEEN 1000000000000 AND 100000000000000),
  origin          TEXT    NOT NULL,   -- human, peer, task_notification, scheduled, system, ...
  permission_mode TEXT,               -- the line's permissionMode (B-500, G-451)
  from_action_id  TEXT REFERENCES actions (id) DEFERRABLE INITIALLY DEFERRED,  -- the SendMessage that delivered it
  source_id       INTEGER NOT NULL REFERENCES sources (id), at_offset INTEGER NOT NULL
) STRICT;
CREATE INDEX prompts_by_session ON prompts (session_id, at);

-- One per API call. Claude writes one call over one to four lines with the same message.id
-- and the same usage (measured: 0 of 14,125 ids differed), counted once. An API error is a
-- line with model '<synthetic>' and zero usage: it goes to failures, never here.
CREATE TABLE calls (
  id              TEXT PRIMARY KEY,   -- message.id
  session_id      TEXT    NOT NULL REFERENCES sessions (id) DEFERRABLE INITIALLY DEFERRED,
  seq             INTEGER NOT NULL,   -- the call's order in its session; timestamps tie at the ms
  prompt_id       TEXT REFERENCES prompts (id) DEFERRABLE INITIALLY DEFERRED,
  at              INTEGER NOT NULL CHECK (at BETWEEN 1000000000000 AND 100000000000000),
  model           TEXT    NOT NULL CHECK (model <> '<synthetic>'),  -- what answered
  requested_model TEXT,               -- what was asked; differs on a fallback
  effort          TEXT,               -- the line's top-level effort
  service_tier    TEXT, speed TEXT,
  sidechain       INTEGER NOT NULL DEFAULT 0 CHECK (sidechain IN (0, 1)),
  branch          TEXT,               -- gitBranch at the call
  stop_reason     TEXT,
  duration_ms     INTEGER CHECK (duration_ms IS NULL OR duration_ms >= 0),
  tokens_in       INTEGER NOT NULL DEFAULT 0 CHECK (tokens_in >= 0),
  tokens_out      INTEGER NOT NULL DEFAULT 0 CHECK (tokens_out >= 0),   -- includes thinking
  thinking_out    INTEGER NOT NULL DEFAULT 0 CHECK (thinking_out >= 0), -- output_tokens_details.thinking_tokens
  cache_read      INTEGER NOT NULL DEFAULT 0 CHECK (cache_read >= 0),
  cache_5m        INTEGER NOT NULL DEFAULT 0 CHECK (cache_5m >= 0),
  cache_1h        INTEGER NOT NULL DEFAULT 0 CHECK (cache_1h >= 0),
  web_searches    INTEGER NOT NULL DEFAULT 0 CHECK (web_searches >= 0),
  source_id       INTEGER NOT NULL REFERENCES sources (id), at_offset INTEGER NOT NULL,
  UNIQUE (session_id, seq),
  UNIQUE (source_id, at_offset)
) STRICT;
CREATE INDEX calls_by_session ON calls (session_id, at);
CREATE INDEX calls_by_at      ON calls (at);

-- One per tool call. target is what transcript.target() yields today for the view, through
-- redact.Shapes().String, at most 120 bytes: a path, a pattern, a URL, a command past its env prefix.
-- target_sum is the sha256 of the whole normalised input, so a repeat is found without the text.
CREATE TABLE actions (
  id                 TEXT PRIMARY KEY,   -- tool_use_id
  call_id            TEXT    NOT NULL REFERENCES calls (id) ON DELETE CASCADE,
  session_id         TEXT    NOT NULL REFERENCES sessions (id) DEFERRABLE INITIALLY DEFERRED,
  at                 INTEGER NOT NULL CHECK (at BETWEEN 1000000000000 AND 100000000000000),
  tool               TEXT    NOT NULL,   -- Read, Edit, Bash, Agent, SendMessage, mcp__x__y, verbatim
  mcp_server         TEXT,
  target             TEXT,
  target_sum         BLOB,
  async              INTEGER NOT NULL DEFAULT 0 CHECK (async IN (0, 1)),  -- run_in_background, a monitor
  task_id            TEXT,                -- the background task; ended by its notification
  ok                 INTEGER CHECK (ok IS NULL OR ok IN (0, 1)),            -- NULL while pending
  ended_at           INTEGER CHECK (ended_at IS NULL OR ended_at >= at),
  result_offset      INTEGER,             -- the tool_result's line
  result_bytes       INTEGER CHECK (result_bytes IS NULL OR result_bytes >= 0),  -- what came back into context
  spawned_session_id TEXT REFERENCES sessions (id) DEFERRABLE INITIALLY DEFERRED,  -- the subagent an Agent call started
  source_id          INTEGER NOT NULL REFERENCES sources (id), at_offset INTEGER NOT NULL
) STRICT;
CREATE INDEX actions_by_session ON actions (session_id, at);
CREATE INDEX actions_by_call    ON actions (call_id);
CREATE INDEX actions_by_target  ON actions (session_id, target_sum);

-- A tool's kind is a derivation, so it is a row to join, not a column to rewrite.
CREATE TABLE tool_kinds (
  tool TEXT PRIMARY KEY,
  kind TEXT NOT NULL CHECK (kind IN ('read', 'write', 'run', 'search', 'web', 'spawn', 'message', 'mcp', 'other'))
) STRICT;  -- mcp__* matches by prefix in the view

-- A message between sessions: what coordination costs, both ends.
CREATE TABLE messages (
  action_id     TEXT PRIMARY KEY REFERENCES actions (id) ON DELETE CASCADE,  -- the sender's SendMessage
  to_session_id TEXT REFERENCES sessions (id) DEFERRABLE INITIALLY DEFERRED,  -- NULL: not delivered, or not ours
  delivered_at  INTEGER,
  bytes         INTEGER NOT NULL CHECK (bytes >= 0)
) STRICT;

-- What the hooks said (S2), one row per spool line. Kept 7 days (D5).
CREATE TABLE events (
  source_id INTEGER NOT NULL REFERENCES sources (id),
  at_offset INTEGER NOT NULL,
  at        INTEGER NOT NULL CHECK (at BETWEEN 1000000000000 AND 100000000000000),
  session   TEXT    NOT NULL,
  project   TEXT, agent TEXT,              -- what the line said
  kind      TEXT    NOT NULL,              -- SessionStart, Stop, Notification, ...
  PRIMARY KEY (source_id, at_offset)
) STRICT, WITHOUT ROWID;
CREATE INDEX events_by_session ON events (session, at DESC);
CREATE INDEX events_by_at      ON events (at);

-- A compaction: Claude's compact_boundary line, with what it dropped and kept.
CREATE TABLE compactions (
  source_id   INTEGER NOT NULL REFERENCES sources (id),
  at_offset   INTEGER NOT NULL,
  session_id  TEXT    NOT NULL REFERENCES sessions (id) DEFERRABLE INITIALLY DEFERRED,
  at          INTEGER NOT NULL CHECK (at BETWEEN 1000000000000 AND 100000000000000),
  trigger     TEXT,                        -- auto, manual, verbatim
  pre_tokens  INTEGER, post_tokens INTEGER, dropped INTEGER,
  PRIMARY KEY (source_id, at_offset)
) STRICT, WITHOUT ROWID;
CREATE INDEX compactions_by_session ON compactions (session_id, at);

-- Spend that bought nothing: an API error line, a rate limit, a refusal.
-- A retry inside one call is not a line; it shows only as session_totals.api_ms - api_ms_no_retry.
CREATE TABLE failures (
  source_id   INTEGER NOT NULL REFERENCES sources (id),
  at_offset   INTEGER NOT NULL,
  session_id  TEXT    NOT NULL REFERENCES sessions (id) DEFERRABLE INITIALLY DEFERRED,
  at          INTEGER NOT NULL CHECK (at BETWEEN 1000000000000 AND 100000000000000),
  kind        TEXT    NOT NULL CHECK (kind IN ('api_error', 'rate_limit', 'overloaded', 'refused')),
  detail      TEXT,                        -- the error's code (server_error), never its text
  PRIMARY KEY (source_id, at_offset)
) STRICT, WITHOUT ROWID;
CREATE INDEX failures_by_session ON failures (session_id, at);

-- What a session was working on, over time, from each source that says so. One open row
-- per (session, how); work_v picks by precedence dispatch > pr-link > branch > now-line.
CREATE TABLE work (
  session_id  TEXT    NOT NULL REFERENCES sessions (id) DEFERRABLE INITIALLY DEFERRED,
  how         TEXT    NOT NULL CHECK (how IN ('dispatch', 'pr-link', 'branch', 'now-line')),
  from_at     INTEGER NOT NULL CHECK (from_at BETWEEN 1000000000000 AND 100000000000000),
  to_at       INTEGER CHECK (to_at IS NULL OR to_at >= from_at),
  ticket      TEXT    NOT NULL,            -- 'owner/repo#123'
  source_id   INTEGER NOT NULL REFERENCES sources (id), at_offset INTEGER NOT NULL,
  PRIMARY KEY (session_id, how, from_at)
) STRICT, WITHOUT ROWID;
CREATE UNIQUE INDEX work_open   ON work (session_id, how) WHERE to_at IS NULL;
CREATE INDEX        work_ticket ON work (ticket);

-- How the work ended, from the ledger and the run logs (later the forge, D25).
CREATE TABLE outcomes (
  ticket    TEXT    NOT NULL,
  at        INTEGER NOT NULL CHECK (at BETWEEN 1000000000000 AND 100000000000000),
  kind      TEXT    NOT NULL CHECK (kind IN ('pr_opened', 'refused', 'proven', 'failed_gate', 'merged', 'reverted', 'closed_unmerged')),
  ref       TEXT    NOT NULL DEFAULT '',   -- the PR, the commit, the run log's line
  machine   TEXT    NOT NULL,
  source_id INTEGER NOT NULL REFERENCES sources (id), at_offset INTEGER NOT NULL,
  PRIMARY KEY (ticket, at, kind, ref)
) STRICT, WITHOUT ROWID;

-- What the work produced. Claude's own totalLinesAdded/Removed per session is the cross-check.
CREATE TABLE commits (
  ref        TEXT PRIMARY KEY,             -- the commit
  ticket     TEXT,
  session_id TEXT REFERENCES sessions (id) DEFERRABLE INITIALLY DEFERRED,
  at         INTEGER NOT NULL CHECK (at BETWEEN 1000000000000 AND 100000000000000),
  files      INTEGER NOT NULL CHECK (files >= 0),
  added      INTEGER NOT NULL CHECK (added >= 0),
  removed    INTEGER NOT NULL CHECK (removed >= 0),
  source_id  INTEGER NOT NULL REFERENCES sources (id), at_offset INTEGER NOT NULL
) STRICT;
CREATE INDEX commits_by_ticket ON commits (ticket);
CREATE TABLE prs (                        -- from Claude's pr-link lines
  repo       TEXT    NOT NULL, number INTEGER NOT NULL,
  ticket     TEXT,
  session_id TEXT REFERENCES sessions (id) DEFERRABLE INITIALLY DEFERRED,
  opened_at  INTEGER NOT NULL CHECK (opened_at BETWEEN 1000000000000 AND 100000000000000),
  source_id  INTEGER NOT NULL REFERENCES sources (id), at_offset INTEGER NOT NULL,
  PRIMARY KEY (repo, number)
) STRICT, WITHOUT ROWID;

-- Who an agent was, over time: the roster changes, and so do accounts. One open row each.
CREATE TABLE agents (
  machine   TEXT    NOT NULL,
  project   TEXT    NOT NULL,
  agent     TEXT    NOT NULL,
  from_at   INTEGER NOT NULL CHECK (from_at BETWEEN 1000000000000 AND 100000000000000),
  to_at     INTEGER CHECK (to_at IS NULL OR to_at >= from_at),
  kind TEXT, team TEXT, model TEXT, effort TEXT, permission_mode TEXT,
  account   TEXT,                          -- cswap's label, never a credential (R6)
  PRIMARY KEY (machine, project, agent, from_at)
) STRICT, WITHOUT ROWID;
CREATE UNIQUE INDEX agents_open ON agents (machine, project, agent) WHERE to_at IS NULL;

-- What skein itself did: every ledger line, with its reason, who asked, and the exit it saw.
CREATE TABLE skein_actions (
  source_id INTEGER NOT NULL REFERENCES sources (id),
  at_offset INTEGER NOT NULL,
  at        INTEGER NOT NULL CHECK (at BETWEEN 1000000000000 AND 100000000000000),
  project   TEXT, agent TEXT,
  action    TEXT    NOT NULL,              -- the ledger's: started, resumed, queued, refused, adopted, sent, stopped
  reason    TEXT,                          -- the guard's code: cap, share, phase, memory, account
  by        TEXT,                          -- who asked: an agent, or the operator
  exit      INTEGER,
  config    TEXT,
  PRIMARY KEY (source_id, at_offset)
) STRICT, WITHOUT ROWID;
CREATE INDEX skein_actions_by_agent ON skein_actions (project, agent, at);

-- Prices by model and day, from a file in skein's config (meta.prices_file), never hard-coded.
-- Cost is computed at query time; a price change never rewrites history. Global, not per machine.
CREATE TABLE prices (
  model               TEXT NOT NULL,
  from_day            TEXT NOT NULL CHECK (from_day GLOB '[0-9][0-9][0-9][0-9]-[0-9][0-9]-[0-9][0-9]'),
  currency            TEXT NOT NULL DEFAULT 'USD',
  per_mtok_in         REAL, per_mtok_out REAL,
  per_mtok_cache_read REAL, per_mtok_cache_5m REAL, per_mtok_cache_1h REAL,
  per_mtok_in_long    REAL, per_mtok_out_long REAL,   -- past the long-context boundary in meta
  per_search          REAL,
  PRIMARY KEY (model, from_day)
) STRICT, WITHOUT ROWID;

-- The one rollup table: per session, minute and model, written in the same transaction as
-- the calls it summarises, and held equal to minutes_v by a test. The view's history reads it.
CREATE TABLE minutes (
  session_id  TEXT    NOT NULL REFERENCES sessions (id) DEFERRABLE INITIALLY DEFERRED,
  minute_at   INTEGER NOT NULL CHECK (minute_at % 60000 = 0),
  model       TEXT    NOT NULL DEFAULT '',
  tokens_in   INTEGER NOT NULL DEFAULT 0, tokens_out INTEGER NOT NULL DEFAULT 0,
  thinking    INTEGER NOT NULL DEFAULT 0,
  cache_read  INTEGER NOT NULL DEFAULT 0, cache_write INTEGER NOT NULL DEFAULT 0,
  prompts     INTEGER NOT NULL DEFAULT 0, calls INTEGER NOT NULL DEFAULT 0,
  actions     INTEGER NOT NULL DEFAULT 0, errors INTEGER NOT NULL DEFAULT 0,
  compactions INTEGER NOT NULL DEFAULT 0,
  context_max INTEGER NOT NULL DEFAULT 0,  -- the largest context of a call in the minute
  PRIMARY KEY (session_id, minute_at, model)   -- prompts and compactions have no model: they sit on model ''
) STRICT, WITHOUT ROWID;
CREATE INDEX minutes_by_at ON minutes (minute_at);
`

// views are the design's views: the contract every reader queries.
const views = `
-- work_v: one ticket per session over time, by precedence. No row: unattributed, never guessed.
CREATE VIEW work_v AS
SELECT session_id, from_at, to_at, ticket, how FROM (
  SELECT w.*, row_number() OVER (PARTITION BY session_id, from_at ORDER BY
    CASE how WHEN 'dispatch' THEN 0 WHEN 'pr-link' THEN 1 WHEN 'branch' THEN 2 ELSE 3 END) AS rn
  FROM work w) WHERE rn = 1;

-- subagent_ticket_v: a subagent's ticket is its parent's at the moment it was spawned, up four levels.
CREATE VIEW subagent_ticket_v AS
WITH RECURSIVE up (session_id, via, at, depth) AS (
  SELECT s.id, s.parent_session_id, coalesce(pa.at, s.started_at), 1
    FROM sessions s LEFT JOIN actions pa ON pa.spawned_session_id = s.id
   WHERE s.parent_session_id IS NOT NULL
  UNION ALL
  SELECT u.session_id, p.parent_session_id, coalesce(pa.at, p.started_at), u.depth + 1
    FROM up u JOIN sessions p ON p.id = u.via LEFT JOIN actions pa ON pa.spawned_session_id = p.id
   WHERE p.parent_session_id IS NOT NULL AND u.depth < 4)
SELECT u.session_id, w.ticket, w.how, min(u.depth) AS depth
  FROM up u JOIN work_v w ON w.session_id = u.via AND u.at >= w.from_at AND (w.to_at IS NULL OR u.at < w.to_at)
 GROUP BY u.session_id;

-- call_ticket_v: a call's ticket is its session's work row at the call's time, else its spawn's.
CREATE VIEW call_ticket_v AS
SELECT c.id AS call_id, w.ticket, w.how, 0 AS depth
  FROM calls c JOIN work_v w ON w.session_id = c.session_id AND c.at >= w.from_at AND (w.to_at IS NULL OR c.at < w.to_at)
UNION ALL
SELECT c.id, st.ticket, st.how, st.depth
  FROM calls c JOIN subagent_ticket_v st ON st.session_id = c.session_id
 WHERE NOT EXISTS (SELECT 1 FROM work w WHERE w.session_id = c.session_id);

-- call_cost_v: the price in force on the call's day. priced = 0 is reported, never summed as free.
CREATE VIEW call_cost_v AS
SELECT c.id AS call_id, c.model, c.at, p.from_day IS NOT NULL AS priced, p.currency,
       (c.tokens_in * p.per_mtok_in + c.tokens_out * p.per_mtok_out + c.cache_read * p.per_mtok_cache_read
        + c.cache_5m * p.per_mtok_cache_5m + c.cache_1h * p.per_mtok_cache_1h) / 1e6
        + c.web_searches * coalesce(p.per_search, 0) AS cost
  FROM calls c LEFT JOIN prices p ON p.model = c.model
   AND p.from_day = (SELECT max(from_day) FROM prices WHERE model = c.model AND from_day <= date(c.at / 1000, 'unixepoch'));

-- calls_v: the wide view every question starts from.
CREATE VIEW calls_v AS
SELECT c.*, datetime(c.at / 1000, 'unixepoch') AS at_utc,
       c.tokens_in + c.cache_read + c.cache_5m + c.cache_1h AS context,
       s.kind AS session_kind, s.project, s.agent, s.parent_session_id, s.machine,
       CASE WHEN s.agent IS NULL THEN 'person' ELSE 'fleet' END AS owner,
       ag.kind AS agent_kind, ag.team, ag.model AS configured_model, ag.account,
       t.ticket, t.how AS ticket_how, k.cost, k.priced, k.currency
  FROM calls c JOIN sessions s ON s.id = c.session_id
  LEFT JOIN agents ag ON ag.machine = s.machine AND ag.project = s.project AND ag.agent = s.agent
                      AND c.at >= ag.from_at AND (ag.to_at IS NULL OR c.at < ag.to_at)
  LEFT JOIN call_ticket_v t ON t.call_id = c.id
  LEFT JOIN call_cost_v   k ON k.call_id = c.id;

-- action_cost_v: the apportionment rule (D10), in one place, in tokens.
-- out: the call's output, split evenly over its actions. in: the NEXT call's fresh input
-- (what this call's results added to the context), split by result_bytes. cache_read is the
-- rent of carrying the context and is charged to the session, never to one action.
CREATE VIEW action_cost_v AS
WITH nxt AS (SELECT id, session_id, tokens_out,
                    lead(tokens_in + cache_5m + cache_1h) OVER (PARTITION BY session_id ORDER BY seq) AS next_in
               FROM calls),
     sh  AS (SELECT a.id AS action_id, a.call_id, a.tool, coalesce(k.kind, CASE WHEN a.tool LIKE 'mcp__%' THEN 'mcp' ELSE 'other' END) AS kind,
                    a.result_bytes,
                    sum(coalesce(a.result_bytes, 0)) OVER (PARTITION BY a.call_id) AS call_bytes,
                    count(*) OVER (PARTITION BY a.call_id) AS call_actions
               FROM actions a LEFT JOIN tool_kinds k ON k.tool = a.tool)
SELECT sh.action_id, sh.call_id, n.session_id, sh.kind, sh.tool,
       1.0 * n.tokens_out / sh.call_actions AS out_share,
       CASE WHEN sh.call_bytes > 0 THEN 1.0 * coalesce(n.next_in, 0) * coalesce(sh.result_bytes, 0) / sh.call_bytes
            ELSE 1.0 * coalesce(n.next_in, 0) / sh.call_actions END AS in_share
  FROM sh JOIN nxt n ON n.id = sh.call_id;

-- minutes_v: what minutes must equal. A test runs minutes EXCEPT minutes_v, and the reverse,
-- and expects nothing. An action's model is its call's; a prompt and a compaction have none
-- and sit on the row with model '', so a sum over models counts each once.
CREATE VIEW minutes_v AS
WITH c AS (SELECT session_id, at / 60000 * 60000 AS minute_at, model,
                  sum(tokens_in) tokens_in, sum(tokens_out) tokens_out, sum(thinking_out) thinking,
                  sum(cache_read) cache_read, sum(cache_5m + cache_1h) cache_write, count(*) calls,
                  max(tokens_in + cache_read + cache_5m + cache_1h) context_max
             FROM calls GROUP BY 1, 2, 3),
     a AS (SELECT a.session_id, a.at / 60000 * 60000 AS minute_at, c.model, count(*) actions, sum(a.ok = 0) errors
             FROM actions a JOIN calls c ON c.id = a.call_id GROUP BY 1, 2, 3),
     p AS (SELECT session_id, at / 60000 * 60000 AS minute_at, '' AS model, count(*) prompts FROM prompts GROUP BY 1, 2),
     x AS (SELECT session_id, at / 60000 * 60000 AS minute_at, '' AS model, count(*) compactions FROM compactions GROUP BY 1, 2),
     k AS (SELECT session_id, minute_at, model FROM c UNION SELECT session_id, minute_at, model FROM a
           UNION SELECT session_id, minute_at, model FROM p UNION SELECT session_id, minute_at, model FROM x)
SELECT k.session_id, k.minute_at, k.model,
       coalesce(c.tokens_in, 0) tokens_in, coalesce(c.tokens_out, 0) tokens_out, coalesce(c.thinking, 0) thinking,
       coalesce(c.cache_read, 0) cache_read, coalesce(c.cache_write, 0) cache_write,
       coalesce(p.prompts, 0) prompts, coalesce(c.calls, 0) calls, coalesce(a.actions, 0) actions, coalesce(a.errors, 0) errors,
       coalesce(x.compactions, 0) compactions, coalesce(c.context_max, 0) context_max
  FROM k LEFT JOIN c USING (session_id, minute_at, model) LEFT JOIN a USING (session_id, minute_at, model)
         LEFT JOIN p USING (session_id, minute_at, model) LEFT JOIN x USING (session_id, minute_at, model);

-- ticket_outcome_v: how each ticket stands now.
CREATE VIEW ticket_outcome_v AS
SELECT ticket, kind AS ended, ref, max(at) AS ended_at FROM outcomes GROUP BY ticket;
`

// A ddl is one statement of a minor. One that adds a column names its
// table and column, and runs only where the table lacks it: ALTER TABLE has
// no IF NOT EXISTS.
type ddl struct{ table, column, sql string }

// minors are what each minor past 2.0 adds, by its number, each statement
// additive and idempotent. A new index is made at 2.0 and
// has them applied as an old one does, so the two hold the same schema.
var minors = [][]ddl{
	1: append([]ddl{ // 2.1: what the view's File reads that 2.0 has no table for
		{sql: `
-- A message another session sent this one: a peer prompt, a queued one, or the older
-- <cross-session-message> wrapper, one row per message its line holds.
CREATE TABLE IF NOT EXISTS received (
  source_id  INTEGER NOT NULL REFERENCES sources (id),
  at_offset  INTEGER NOT NULL,
  seq        INTEGER NOT NULL CHECK (seq >= 0),          -- its place among its line's messages
  session_id TEXT REFERENCES sessions (id) DEFERRABLE INITIALLY DEFERRED,
  at         INTEGER NOT NULL CHECK (at BETWEEN 1000000000000 AND 100000000000000),
  from_name  TEXT,                                       -- the sender as the line names it, through redact
  text_sum   TEXT,                                       -- its text's key: sha256 of its words, 16 bytes, hex
  msg_id     TEXT,                                       -- Claude's msg_id, which the sender's messages.msg_id names
  line_bytes INTEGER NOT NULL CHECK (line_bytes > 0),    -- the line's length: with at_offset, where its text is
  PRIMARY KEY (source_id, at_offset, seq)
) STRICT, WITHOUT ROWID`},
		{sql: `CREATE INDEX IF NOT EXISTS received_by_session ON received (session_id, at)`},
		{sql: `
-- Work a tool call left running, or a subagent it ran, in the state the newest line gives it.
CREATE TABLE IF NOT EXISTS backgrounds (
  action_id  TEXT PRIMARY KEY,                           -- the tool_use id that started it
  session_id TEXT REFERENCES sessions (id) DEFERRABLE INITIALLY DEFERRED,
  kind       TEXT    NOT NULL CHECK (kind IN ('shell', 'monitor', 'workflow', 'subagent')),
  what       TEXT,                                       -- a command, a description or a name, through redact, at most 120 bytes
  at         INTEGER NOT NULL CHECK (at BETWEEN 1000000000000 AND 100000000000000),
  ended_at   INTEGER CHECK (ended_at IS NULL OR ended_at >= at),
  status     TEXT    NOT NULL,                           -- launched, running, completed, failed, or the notification's word, verbatim
  tokens     INTEGER CHECK (tokens IS NULL OR tokens >= 0),  -- a foreground subagent's total, from its result
  async      INTEGER NOT NULL DEFAULT 0 CHECK (async IN (0, 1)),
  task_id    TEXT,                                       -- the id its result named, which its notification names again
  source_id  INTEGER NOT NULL REFERENCES sources (id), at_offset INTEGER NOT NULL  -- the line that started it
) STRICT`},
		{sql: `CREATE INDEX IF NOT EXISTS backgrounds_by_session ON backgrounds (session_id, at)`},
		{sql: `CREATE INDEX IF NOT EXISTS backgrounds_by_source  ON backgrounds (source_id, at_offset)`},
		{sql: `
-- A file's first timed line, and each after 30 minutes of quiet: a start or a resume.
CREATE TABLE IF NOT EXISTS starts (
  source_id INTEGER NOT NULL REFERENCES sources (id),
  at_offset INTEGER NOT NULL,
  at        INTEGER NOT NULL CHECK (at BETWEEN 1000000000000 AND 100000000000000),
  PRIMARY KEY (source_id, at_offset)
) STRICT, WITHOUT ROWID`},
		{sql: `DROP VIEW IF EXISTS trace_v`},
		{sql: traceV},
	}, columns("messages", "to_name TEXT", "summary TEXT", "text_sum TEXT", "msg_id TEXT",
		"ok INTEGER CHECK (ok IS NULL OR ok IN (0, 1))",
		"line_bytes INTEGER CHECK (line_bytes IS NULL OR line_bytes > 0)")...),
	2: { // 2.2: a source's prompts, for its Past
		{sql: `CREATE INDEX IF NOT EXISTS prompts_by_source ON prompts (source_id, at_offset)`},
	},
	3: { // 2.3: a call has one ticket, the best of the work rows open at its time
		{sql: `DROP VIEW IF EXISTS call_ticket_v`},
		{sql: `DROP VIEW IF EXISTS subagent_ticket_v`},
		{sql: subagentTicketV},
		{sql: callTicketV},
	},
	4: { // 2.4: the run logs' NOW lines, and the work they put on an agent's sessions
		{sql: `
-- Every version of an agent's NOW line in a run log, when the commit that wrote it landed. The
-- key is the line's text, digested: a line edited in place is another row, and the rows are its
-- history.
CREATE TABLE IF NOT EXISTS now_lines (
  source_id INTEGER NOT NULL REFERENCES sources (id),
  at_offset INTEGER NOT NULL,
  at        INTEGER NOT NULL CHECK (at BETWEEN 1000000000000 AND 100000000000000),
  project   TEXT    NOT NULL,
  agent     TEXT    NOT NULL,
  ticket    TEXT,                          -- 'owner/repo#123'; NULL: it names none
  PRIMARY KEY (source_id, at_offset)
) STRICT, WITHOUT ROWID`},
		{sql: `CREATE INDEX IF NOT EXISTS now_lines_by_agent ON now_lines (project, agent, at)`},
		{sql: `CREATE INDEX IF NOT EXISTS sessions_by_agent ON sessions (project, agent, started_at) WHERE agent IS NOT NULL`},
		{sql: `
-- now_work: the work each NOW line puts on its agent's sessions, now_work_v's rows kept, so that a
-- call's ticket is read by an index and never by a window over every line (D11's re-measure: a
-- ticket's card took 0.87 s over the view, 0.10 s over the table). A round that writes an agent's
-- NOW lines or sessions writes that agent's rows again, and a test holds them equal to the view.
CREATE TABLE IF NOT EXISTS now_work (
  session_id TEXT    NOT NULL REFERENCES sessions (id) DEFERRABLE INITIALLY DEFERRED,
  project    TEXT    NOT NULL,
  agent      TEXT    NOT NULL,
  from_at    INTEGER NOT NULL CHECK (from_at BETWEEN 1000000000000 AND 100000000000000),
  to_at      INTEGER CHECK (to_at IS NULL OR to_at >= from_at),
  ticket     TEXT    NOT NULL,
  source_id  INTEGER NOT NULL REFERENCES sources (id), at_offset INTEGER NOT NULL,  -- the NOW line's
  PRIMARY KEY (session_id, source_id, at_offset)
) STRICT, WITHOUT ROWID`},
		{sql: `CREATE INDEX IF NOT EXISTS now_work_by_agent  ON now_work (project, agent)`},
		{sql: `CREATE INDEX IF NOT EXISTS now_work_by_ticket ON now_work (ticket)`},
		{sql: `DROP VIEW IF EXISTS call_ticket_v`},
		{sql: `DROP VIEW IF EXISTS subagent_ticket_v`},
		{sql: `DROP VIEW IF EXISTS work_v`},
		{sql: `DROP VIEW IF EXISTS trace_v`},
		{sql: `
-- now_work_v: an agent's NOW line is the work of each of its sessions running from the line to
-- the next, a session running to its end or to the agent's next start. A session that names no
-- agent, one started before the ledger named sessions, has none: never guessed. now_work holds
-- its rows; the view is the rule, for the test that holds the two equal.
CREATE VIEW now_work_v AS
` + fmt.Sprintf(nowWork, "", "")},
		{sql: `
-- work_all_v: every work row, the work table's and the NOW lines'.
CREATE VIEW work_all_v AS
SELECT session_id, how, from_at, to_at, ticket, source_id, at_offset FROM work
UNION ALL
SELECT session_id, 'now-line', from_at, to_at, ticket, source_id, at_offset FROM now_work`},
		{sql: `
-- work_v: one ticket per session over time, by precedence. No row: unattributed, never guessed.
CREATE VIEW work_v AS
SELECT session_id, from_at, to_at, ticket, how FROM (
  SELECT w.*, row_number() OVER (PARTITION BY session_id, from_at ORDER BY
    CASE how WHEN 'dispatch' THEN 0 WHEN 'pr-link' THEN 1 WHEN 'branch' THEN 2 ELSE 3 END) AS rn
  FROM work_all_v w) WHERE rn = 1`},
		{sql: subagentTicketAllV},
		{sql: callTicketAllV},
		{sql: traceV + `
UNION ALL SELECT 'now_lines', n.agent || '/' || n.at, s.machine, s.path, n.at_offset, s.gone_at FROM now_lines n JOIN sources s ON s.id = n.source_id`},
	},
	5: append( // 2.5: what a hook event adds to its kind, which the state it sets reads
		columns("events", "detail TEXT"), // an attention's why: permission, question, idle
		ddl{sql: `CREATE INDEX IF NOT EXISTS events_by_session_kind ON events (session, kind, at)`}),
	6: { // 2.6: each hold of a machine job's slot (G-537)
		{sql: `
-- One hold of a job's slot, from the ledger's line at its release: a holder killed before then
-- wrote none, so it is not here, and is never counted as 0.
CREATE TABLE IF NOT EXISTS job_takes (
  source_id  INTEGER NOT NULL REFERENCES sources (id),
  at_offset  INTEGER NOT NULL,
  project    TEXT,
  by         TEXT,                          -- who took it: an agent, or NULL for a person
  job        TEXT    NOT NULL,
  command    TEXT    NOT NULL,              -- masked, through redact
  started_at INTEGER NOT NULL CHECK (started_at BETWEEN 1000000000000 AND 100000000000000),
  ended_at   INTEGER NOT NULL CHECK (ended_at >= started_at),
  waited_s   INTEGER NOT NULL CHECK (waited_s >= 0),
  PRIMARY KEY (source_id, at_offset)
) STRICT, WITHOUT ROWID`},
		{sql: `DROP VIEW IF EXISTS job_nights_v`},
		{sql: `
-- Slot takes per script per night, a night being the UTC day a hold started in. Only holds that
-- released are counted.
CREATE VIEW job_nights_v AS
SELECT started_at / 86400000 * 86400000 AS night_at, job, command, count(*) AS takes,
       sum(waited_s) AS waited_s, sum(ended_at - started_at) / 1000 AS held_s
  FROM job_takes GROUP BY started_at / 86400000, job, command`},
	},
	7: { // 2.7: each call an agent made of the forge's program through skein's shim (#3586)
		{sql: `
-- A call an agent made of the forge's program through skein's shim, one row per spool line: which
-- API it reached, rest or graphql, and whether it wrote. Kept as long as the events (EventsKeep).
CREATE TABLE IF NOT EXISTS forge_calls (
  source_id INTEGER NOT NULL REFERENCES sources (id),
  at_offset INTEGER NOT NULL,
  at        INTEGER NOT NULL CHECK (at BETWEEN 1000000000000 AND 100000000000000),
  project   TEXT    NOT NULL,
  agent     TEXT    NOT NULL,
  api       TEXT    NOT NULL CHECK (api IN ('rest', 'graphql')),
  write     INTEGER NOT NULL CHECK (write IN (0, 1)),
  PRIMARY KEY (source_id, at_offset)
) STRICT, WITHOUT ROWID`},
		{sql: `CREATE INDEX IF NOT EXISTS forge_calls_by_at ON forge_calls (at)`},
	},
}

// nowWork is the rule that makes now_work's rows, with a filter on the
// sessions (%[1]s) and the lines (%[2]s): unfiltered it is now_work_v, and
// filtered to one agent it is what a round writes for that agent. Both
// windows are partitioned by project and agent, so one agent's rows are
// the same either way.
const nowWork = `WITH runs AS (
  SELECT id, project, agent, started_at,
         coalesce(ended_at, lead(started_at) OVER (PARTITION BY project, agent ORDER BY started_at)) AS ended_at
    FROM sessions WHERE agent IS NOT NULL AND kind = 'main'%[1]s),
lines AS (
  SELECT project, agent, at, ticket, source_id, at_offset,
         lead(at) OVER (PARTITION BY project, agent ORDER BY at, at_offset) AS next_at
    FROM now_lines%[2]s)
SELECT r.id AS session_id, r.project, r.agent, max(l.at, r.started_at) AS from_at,
       CASE WHEN l.next_at IS NULL THEN r.ended_at WHEN r.ended_at IS NULL THEN l.next_at
            ELSE min(l.next_at, r.ended_at) END AS to_at,
       l.ticket, l.source_id, l.at_offset
  FROM lines l JOIN runs r ON r.project = l.project AND r.agent = l.agent
   AND (r.ended_at IS NULL OR l.at < r.ended_at) AND (l.next_at IS NULL OR l.next_at > r.started_at)
 WHERE l.ticket IS NOT NULL`

// stNowWorkFill makes one agent's now_work rows from its lines and
// sessions, read by the agent's indexes.
var stNowWorkFill = `INSERT INTO now_work (session_id, project, agent, from_at, to_at, ticket, source_id, at_offset)
` + fmt.Sprintf(nowWork, " AND project = :project AND agent = :agent", " WHERE project = :project AND agent = :agent")

// The ticket views as 2.4 makes them, over work and now_work. A call's
// work row is the one no other open at its time beats, where 2.3 numbered
// every row with a window (0.87 s to 0.18 s for a ticket's
// card, measured); the order is 2.3's, then the row's place in its file, so
// a tie is broken the same way every time. Each reads the two tables by
// their session keys, never work_all_v, which a correlated read would make
// whole each time; CROSS JOIN keeps calls read by session, from the work
// rows a ticket names.
const (
	subagentTicketAllV = `
-- subagent_ticket_v: a subagent's ticket is its parent's at the moment it was spawned, up four
-- levels: the nearest level that has one, and there the best work row open, as call_ticket_v's.
CREATE VIEW subagent_ticket_v AS
WITH RECURSIVE up (session_id, via, at, depth) AS (
  SELECT s.id, s.parent_session_id, coalesce(pa.at, s.started_at), 1
    FROM sessions s LEFT JOIN actions pa ON pa.spawned_session_id = s.id
   WHERE s.parent_session_id IS NOT NULL
  UNION ALL
  SELECT u.session_id, p.parent_session_id, coalesce(pa.at, p.started_at), u.depth + 1
    FROM up u JOIN sessions p ON p.id = u.via LEFT JOIN actions pa ON pa.spawned_session_id = p.id
   WHERE p.parent_session_id IS NOT NULL AND u.depth < 4),
open (session_id, ticket, how, depth, from_at) AS (
  SELECT u.session_id, w.ticket, w.how, u.depth, w.from_at
    FROM up u CROSS JOIN work w ON w.session_id = u.via AND u.at >= w.from_at AND (w.to_at IS NULL OR u.at < w.to_at)
  UNION ALL
  SELECT u.session_id, n.ticket, 'now-line', u.depth, n.from_at
    FROM up u CROSS JOIN now_work n ON n.session_id = u.via AND u.at >= n.from_at AND (n.to_at IS NULL OR u.at < n.to_at))
SELECT session_id, ticket, how, depth FROM (
  SELECT o.*, row_number() OVER (PARTITION BY o.session_id ORDER BY o.depth,
    CASE o.how WHEN 'dispatch' THEN 0 WHEN 'pr-link' THEN 1 WHEN 'branch' THEN 2 ELSE 3 END, o.from_at DESC) AS rn
    FROM open o)
 WHERE rn = 1`
	callTicketAllV = `
-- call_ticket_v: a call's ticket is the best of its session's work rows open at the call's time,
-- dispatch > pr-link > branch > now-line and the newest of one how, else its spawn's: one row
-- a call, so calls_v counts each call once.
CREATE VIEW call_ticket_v AS
SELECT c.id AS call_id, w.ticket, w.how, 0 AS depth
  FROM work_all_v w CROSS JOIN calls c ON c.session_id = w.session_id AND c.at >= w.from_at AND (w.to_at IS NULL OR c.at < w.to_at)
 WHERE NOT EXISTS (
   SELECT 1 FROM work x
    WHERE x.session_id = w.session_id AND c.at >= x.from_at AND (x.to_at IS NULL OR c.at < x.to_at)
      AND (CASE x.how WHEN 'dispatch' THEN 0 WHEN 'pr-link' THEN 1 WHEN 'branch' THEN 2 ELSE 3 END, -x.from_at, x.source_id, x.at_offset)
        < (CASE w.how WHEN 'dispatch' THEN 0 WHEN 'pr-link' THEN 1 WHEN 'branch' THEN 2 ELSE 3 END, -w.from_at, w.source_id, w.at_offset))
   AND NOT EXISTS (
   SELECT 1 FROM now_work x
    WHERE x.session_id = w.session_id AND c.at >= x.from_at AND (x.to_at IS NULL OR c.at < x.to_at)
      AND (3, -x.from_at, x.source_id, x.at_offset)
        < (CASE w.how WHEN 'dispatch' THEN 0 WHEN 'pr-link' THEN 1 WHEN 'branch' THEN 2 ELSE 3 END, -w.from_at, w.source_id, w.at_offset))
UNION ALL
SELECT c.id, st.ticket, st.how, st.depth
  FROM subagent_ticket_v st CROSS JOIN calls c ON c.session_id = st.session_id
 WHERE NOT EXISTS (SELECT 1 FROM work x WHERE x.session_id = st.session_id)
   AND NOT EXISTS (SELECT 1 FROM now_work x WHERE x.session_id = st.session_id)`
)

// subagentTicketV and callTicketV are the ticket views as 2.3 made them,
// over the work table; 2.4 makes them anew over work and now_work.
const subagentTicketV = `
-- subagent_ticket_v: a subagent's ticket is its parent's at the moment it was spawned, up four
-- levels: the nearest level that has one, and there the best work row open, as call_ticket_v's.
CREATE VIEW subagent_ticket_v AS
WITH RECURSIVE up (session_id, via, at, depth) AS (
  SELECT s.id, s.parent_session_id, coalesce(pa.at, s.started_at), 1
    FROM sessions s LEFT JOIN actions pa ON pa.spawned_session_id = s.id
   WHERE s.parent_session_id IS NOT NULL
  UNION ALL
  SELECT u.session_id, p.parent_session_id, coalesce(pa.at, p.started_at), u.depth + 1
    FROM up u JOIN sessions p ON p.id = u.via LEFT JOIN actions pa ON pa.spawned_session_id = p.id
   WHERE p.parent_session_id IS NOT NULL AND u.depth < 4)
SELECT session_id, ticket, how, depth FROM (
  SELECT u.session_id, w.ticket, w.how, u.depth, row_number() OVER (PARTITION BY u.session_id ORDER BY u.depth,
    CASE w.how WHEN 'dispatch' THEN 0 WHEN 'pr-link' THEN 1 WHEN 'branch' THEN 2 ELSE 3 END, w.from_at DESC) AS rn
    FROM up u JOIN work w ON w.session_id = u.via AND u.at >= w.from_at AND (w.to_at IS NULL OR u.at < w.to_at))
 WHERE rn = 1`

const callTicketV = `
-- call_ticket_v: a call's ticket is the best of its session's work rows open at the call's time,
-- dispatch > pr-link > branch > now-line and the newest of one how, else its spawn's: one row
-- a call, so calls_v counts each call once.
CREATE VIEW call_ticket_v AS
SELECT call_id, ticket, how, depth FROM (
  SELECT c.id AS call_id, w.ticket, w.how, 0 AS depth, row_number() OVER (PARTITION BY c.id ORDER BY
    CASE w.how WHEN 'dispatch' THEN 0 WHEN 'pr-link' THEN 1 WHEN 'branch' THEN 2 ELSE 3 END, w.from_at DESC) AS rn
    FROM calls c JOIN work w ON w.session_id = c.session_id AND c.at >= w.from_at AND (w.to_at IS NULL OR c.at < w.to_at))
 WHERE rn = 1
UNION ALL
SELECT c.id, st.ticket, st.how, st.depth
  FROM calls c JOIN subagent_ticket_v st ON st.session_id = c.session_id
 WHERE NOT EXISTS (SELECT 1 FROM work w WHERE w.session_id = c.session_id)`

// traceV is trace_v as 2.1 made it.
const traceV = `
-- trace_v: every fact back to its line, from each table that carries one. tail -c +(at_offset+1) path | head -1
CREATE VIEW trace_v AS
SELECT 'calls' AS "table", c.id AS key, s.machine, s.path, c.at_offset, s.gone_at FROM calls c JOIN sources s ON s.id = c.source_id
UNION ALL SELECT 'actions', a.id, s.machine, s.path, a.at_offset, s.gone_at FROM actions a JOIN sources s ON s.id = a.source_id
UNION ALL SELECT 'prompts', p.id, s.machine, s.path, p.at_offset, s.gone_at FROM prompts p JOIN sources s ON s.id = p.source_id
UNION ALL SELECT 'work', w.session_id || '/' || w.how || '/' || w.from_at, s.machine, s.path, w.at_offset, s.gone_at FROM work w JOIN sources s ON s.id = w.source_id
UNION ALL SELECT 'events', e.session || '/' || e.at, s.machine, s.path, e.at_offset, s.gone_at FROM events e JOIN sources s ON s.id = e.source_id
UNION ALL SELECT 'compactions', c.session_id || '/' || c.at, s.machine, s.path, c.at_offset, s.gone_at FROM compactions c JOIN sources s ON s.id = c.source_id
UNION ALL SELECT 'failures', f.session_id || '/' || f.at, s.machine, s.path, f.at_offset, s.gone_at FROM failures f JOIN sources s ON s.id = f.source_id
UNION ALL SELECT 'outcomes', o.ticket || '/' || o.kind || '/' || o.at, s.machine, s.path, o.at_offset, s.gone_at FROM outcomes o JOIN sources s ON s.id = o.source_id
UNION ALL SELECT 'commits', c.ref, s.machine, s.path, c.at_offset, s.gone_at FROM commits c JOIN sources s ON s.id = c.source_id
UNION ALL SELECT 'prs', p.repo || '#' || p.number, s.machine, s.path, p.at_offset, s.gone_at FROM prs p JOIN sources s ON s.id = p.source_id
UNION ALL SELECT 'skein_actions', k.action || '/' || k.at, s.machine, s.path, k.at_offset, s.gone_at FROM skein_actions k JOIN sources s ON s.id = k.source_id
UNION ALL SELECT 'session_totals', t.session_id || '/' || t.model, s.machine, s.path, t.at_offset, s.gone_at FROM session_totals t JOIN sources s ON s.id = t.source_id
UNION ALL SELECT 'received', r.source_id || '/' || r.at_offset || '/' || r.seq, s.machine, s.path, r.at_offset, s.gone_at FROM received r JOIN sources s ON s.id = r.source_id
UNION ALL SELECT 'backgrounds', b.action_id, s.machine, s.path, b.at_offset, s.gone_at FROM backgrounds b JOIN sources s ON s.id = b.source_id
UNION ALL SELECT 'starts', t.source_id || '/' || t.at_offset, s.machine, s.path, t.at_offset, s.gone_at FROM starts t JOIN sources s ON s.id = t.source_id`

// columns are the statements that add each column to table, each named
// by its definition's first word.
func columns(table string, defs ...string) []ddl {
	var out []ddl
	for _, d := range defs {
		name, _, _ := strings.Cut(d, " ")
		out = append(out, ddl{table, name, "ALTER TABLE " + table + " ADD COLUMN " + d})
	}
	return out
}

// stHasColumn is whether a table has a column, for a ddl that adds one.
const stHasColumn = `SELECT count(*) FROM pragma_table_info(:table) WHERE name = :column`

// childIndexes index the two foreign keys the design left without one. Deleting a
// parent row looks for its children, deferred or not, and without these the
// hourly retention scans calls once per prompt it deletes, and prompts once
// per action (TestRetentionKeepsTheKeysAndScansNothing).
const childIndexes = `
CREATE INDEX calls_by_prompt   ON calls (prompt_id) WHERE prompt_id IS NOT NULL;
CREATE INDEX prompts_by_action ON prompts (from_action_id) WHERE from_action_id IS NOT NULL;
`

// The meta rows the index writes.
const (
	metaMachine  = "machine"
	metaSchema   = "schema"
	metaUnits    = "units"
	metaReadme   = "readme"
	metaBuiltBy  = "built_by"
	metaBuiltAt  = "built_at"
	metaUpkeepAt = "upkeep_at"
)

const (
	stMetaSet = `INSERT INTO meta (key, value) VALUES (:key, :value) ON CONFLICT (key) DO UPDATE SET value = excluded.value`
	stMetaGet = `SELECT value FROM meta WHERE key = :key`
)

// Advance, step 1. stSourceFind is read first, so a file whose head no longer
// matches is retired before the design's upsert refreshes a short head.
const (
	stSourceFind = `SELECT id, "offset", head_len, head_sum FROM sources
 WHERE machine = :machine AND dev = :dev AND ino = :ino AND gone_at IS NULL`
	stSourceUpsert = `INSERT INTO sources (machine, kind, dev, ino, head_len, head_sum, path, first_read_at, last_read_at)
VALUES (:machine, :kind, :dev, :ino, :head_len, :head_sum, :path, :now, :now)
ON CONFLICT (machine, dev, ino) WHERE gone_at IS NULL DO UPDATE SET
   path = excluded.path, last_read_at = excluded.last_read_at,
   head_len = CASE WHEN sources.head_len < 1024 THEN excluded.head_len ELSE sources.head_len END,
   head_sum = CASE WHEN sources.head_len < 1024 THEN excluded.head_sum ELSE sources.head_sum END
RETURNING id, "offset", head_len, head_sum`
	stSourceRetire = `UPDATE sources SET gone_at = :now WHERE id = :id AND gone_at IS NULL`
)

// Advance, step 2: the offset moves only from where it was.
const stSourceAdvance = `UPDATE sources SET "offset" = :to, size = :size, last_read_at = :now
 WHERE id = :id AND "offset" = :from AND gone_at IS NULL`

// Advance, step 3: the facts. Every key is where the fact came from, so a
// replay changes nothing.
const (
	stSession = `INSERT INTO sessions (id, machine, kind, source_id, project, agent, parent_session_id, started_at, ended_at, "end", exit)
VALUES (:id, :machine, :kind, :source, :project, :agent, :parent, :started, :ended, :end, :exit)
ON CONFLICT (id) DO UPDATE SET
   kind = excluded.kind, parent_session_id = excluded.parent_session_id,
   project = coalesce(excluded.project, sessions.project), agent = coalesce(excluded.agent, sessions.agent),
   started_at = min(sessions.started_at, excluded.started_at),
   ended_at = coalesce(excluded.ended_at, sessions.ended_at), "end" = coalesce(excluded."end", sessions."end"),
   exit = coalesce(excluded.exit, sessions.exit)`
	// A stub: a session another file refers to before its own is read. Its
	// own fact fills kind, parent, project and agent.
	// The agent a main session belongs to, for now_work.
	stSessionAgent = `SELECT project, agent FROM sessions WHERE id = :id AND kind = 'main' AND project IS NOT NULL AND agent IS NOT NULL`
	stSessionStub  = `INSERT INTO sessions (id, machine, kind, source_id, started_at) VALUES (:id, :machine, 'main', :source, :at)
ON CONFLICT (id) DO NOTHING`
	stTotal = `INSERT INTO session_totals (session_id, model, tokens_in, tokens_out, thinking, cache_read, cache_write, web_searches,
   cost_usd, lines_added, lines_removed, api_ms, api_ms_no_retry, tool_ms, at, source_id, at_offset)
VALUES (:session, :model, :in, :out, :thinking, :cache_read, :cache_write, :web, :cost, :added, :removed, :api, :api_nr, :tool, :at, :source, :offset)
ON CONFLICT (session_id, model) DO UPDATE SET
   tokens_in = excluded.tokens_in, tokens_out = excluded.tokens_out, thinking = excluded.thinking,
   cache_read = excluded.cache_read, cache_write = excluded.cache_write, web_searches = excluded.web_searches,
   cost_usd = excluded.cost_usd, lines_added = excluded.lines_added, lines_removed = excluded.lines_removed,
   api_ms = excluded.api_ms, api_ms_no_retry = excluded.api_ms_no_retry, tool_ms = excluded.tool_ms,
   at = excluded.at, source_id = excluded.source_id, at_offset = excluded.at_offset
 WHERE excluded.at >= session_totals.at`
	stPrompt = `INSERT INTO prompts (id, session_id, at, origin, permission_mode, from_action_id, source_id, at_offset)
VALUES (:id, :session, :at, :origin, :mode, :from_action, :source, :offset) ON CONFLICT (id) DO NOTHING`
	stCall = `INSERT INTO calls (id, session_id, seq, prompt_id, at, model, requested_model, effort, service_tier, speed, sidechain,
   branch, stop_reason, duration_ms, tokens_in, tokens_out, thinking_out, cache_read, cache_5m, cache_1h, web_searches, source_id, at_offset)
VALUES (:id, :session, :seq, :prompt, :at, :model, :requested, :effort, :tier, :speed, :sidechain,
   :branch, :stop, :duration, :in, :out, :thinking, :cache_read, :cache_5m, :cache_1h, :web, :source, :offset)
ON CONFLICT (id) DO UPDATE SET
   tokens_out = max(calls.tokens_out, excluded.tokens_out), thinking_out = max(calls.thinking_out, excluded.thinking_out),
   web_searches = max(calls.web_searches, excluded.web_searches), stop_reason = coalesce(excluded.stop_reason, calls.stop_reason)`
	stAction = `INSERT INTO actions (id, call_id, session_id, at, tool, mcp_server, target, target_sum, async, task_id, ok, ended_at,
   result_offset, result_bytes, spawned_session_id, source_id, at_offset)
VALUES (:id, :call, :session, :at, :tool, :mcp, :target, :target_sum, :async, :task, :ok, :ended,
   :result_offset, :result_bytes, :spawned, :source, :offset)
ON CONFLICT (id) DO UPDATE SET
   ok = coalesce(excluded.ok, actions.ok), ended_at = coalesce(excluded.ended_at, actions.ended_at),
   result_offset = coalesce(excluded.result_offset, actions.result_offset),
   result_bytes = coalesce(excluded.result_bytes, actions.result_bytes),
   spawned_session_id = coalesce(excluded.spawned_session_id, actions.spawned_session_id)`
	stMessage = `INSERT INTO messages (action_id, to_session_id, delivered_at, bytes, to_name, summary, text_sum, msg_id, ok, line_bytes)
VALUES (:action, :to, :delivered, :bytes, :to_name, :summary, :text_sum, :msg_id, :ok, :line_bytes)
ON CONFLICT (action_id) DO UPDATE SET
   to_session_id = coalesce(excluded.to_session_id, messages.to_session_id),
   delivered_at = coalesce(excluded.delivered_at, messages.delivered_at),
   to_name = coalesce(excluded.to_name, messages.to_name), summary = coalesce(excluded.summary, messages.summary),
   text_sum = coalesce(excluded.text_sum, messages.text_sum), msg_id = coalesce(excluded.msg_id, messages.msg_id),
   ok = coalesce(excluded.ok, messages.ok), line_bytes = coalesce(excluded.line_bytes, messages.line_bytes)`
	stReceived = `INSERT INTO received (source_id, at_offset, seq, session_id, at, from_name, text_sum, msg_id, line_bytes)
VALUES (:source, :offset, :seq, :session, :at, :from, :text_sum, :msg_id, :line_bytes) ON CONFLICT DO NOTHING`
	// A background's fact is its whole state: the newest line's replaces
	// what an earlier one said, and what started it stays.
	stBackground = `INSERT INTO backgrounds (action_id, session_id, kind, what, at, ended_at, status, tokens, async, task_id, source_id, at_offset)
VALUES (:action, :session, :kind, :what, :at, :ended, :status, :tokens, :async, :task, :source, :offset)
ON CONFLICT (action_id) DO UPDATE SET
   ended_at = excluded.ended_at, status = excluded.status, tokens = excluded.tokens, async = excluded.async, task_id = excluded.task_id`
	stStart = `INSERT INTO starts (source_id, at_offset, at) VALUES (:source, :offset, :at) ON CONFLICT DO NOTHING`
	stEvent = `INSERT INTO events (source_id, at_offset, at, session, project, agent, kind, detail)
VALUES (:source, :offset, :at, :session, :project, :agent, :kind, :detail) ON CONFLICT DO NOTHING`
	stCompaction = `INSERT INTO compactions (source_id, at_offset, session_id, at, trigger, pre_tokens, post_tokens, dropped)
VALUES (:source, :offset, :session, :at, :trigger, :pre, :post, :dropped) ON CONFLICT DO NOTHING`
	stFailure = `INSERT INTO failures (source_id, at_offset, session_id, at, kind, detail)
VALUES (:source, :offset, :session, :at, :kind, :detail) ON CONFLICT DO NOTHING`
	// work holds a row per work fact, each until the next fact of its how:
	// one ends the row in force at its time, and goes in ending where the
	// next row begins. Whatever order the facts come in, and however often
	// a file is read again from 0, the rows are the same. A
	// ticket named twice in a row is two rows, which a join by time reads
	// as one.
	stWorkClose = `UPDATE work SET to_at = :at
 WHERE session_id = :s AND how = :how AND from_at < :at AND (to_at IS NULL OR to_at > :at)`
	stWork = `INSERT INTO work (session_id, how, from_at, to_at, ticket, source_id, at_offset)
VALUES (:s, :how, :at, (SELECT min(from_at) FROM work WHERE session_id = :s AND how = :how AND from_at > :at),
        :ticket, :source, :offset) ON CONFLICT DO NOTHING`
	stOutcome = `INSERT INTO outcomes (ticket, at, kind, ref, machine, source_id, at_offset)
VALUES (:ticket, :at, :kind, :ref, :machine, :source, :offset) ON CONFLICT DO NOTHING`
	stCommit = `INSERT INTO commits (ref, ticket, session_id, at, files, added, removed, source_id, at_offset)
VALUES (:ref, :ticket, :session, :at, :files, :added, :removed, :source, :offset) ON CONFLICT DO NOTHING`
	stPR = `INSERT INTO prs (repo, number, ticket, session_id, opened_at, source_id, at_offset)
VALUES (:repo, :number, :ticket, :session, :at, :source, :offset) ON CONFLICT DO NOTHING`
	stJobTake = `INSERT INTO job_takes (source_id, at_offset, project, by, job, command, started_at, ended_at, waited_s)
VALUES (:source, :offset, :project, :by, :job, :command, :started, :ended, :waited) ON CONFLICT DO NOTHING`
	stSkeinAction = `INSERT INTO skein_actions (source_id, at_offset, at, project, agent, action, reason, by, exit, config)
VALUES (:source, :offset, :at, :project, :agent, :action, :reason, :by, :exit, :config) ON CONFLICT DO NOTHING`
	// One agent's now_work, written again: the rows go, and stNowWorkFill
	// makes them again.
	stNowWorkClear = `DELETE FROM now_work WHERE project = :project AND agent = :agent`
	stNowLine      = `INSERT INTO now_lines (source_id, at_offset, at, project, agent, ticket)
VALUES (:source, :offset, :at, :project, :agent, :ticket) ON CONFLICT DO NOTHING`
	stForgeCall = `INSERT INTO forge_calls (source_id, at_offset, at, project, agent, api, write)
VALUES (:source, :offset, :at, :project, :agent, :api, :write) ON CONFLICT DO NOTHING`
	stCheckpoint = `INSERT INTO checkpoints (source_id, format, state, state_sum) VALUES (:id, :format, :state, :sum)
ON CONFLICT (source_id) DO UPDATE SET format = excluded.format, state = excluded.state, state_sum = excluded.state_sum
 WHERE checkpoints.state_sum <> excluded.state_sum`
	stCheckpointDrop = `DELETE FROM checkpoints WHERE source_id = :id`
)

// Settling a round: a reference to a prompt or an action no file read so
// far holds is dropped before the commit checks the deferred keys.
const (
	stSettleCall = `UPDATE calls SET prompt_id = NULL
 WHERE id = :id AND prompt_id IS NOT NULL AND NOT EXISTS (SELECT 1 FROM prompts p WHERE p.id = calls.prompt_id)`
	stSettlePrompt = `UPDATE prompts SET from_action_id = NULL
 WHERE id = :id AND from_action_id IS NOT NULL AND NOT EXISTS (SELECT 1 FROM actions a WHERE a.id = prompts.from_action_id)`
)

// minutes are rewritten for the minutes a round's facts touched, from the
// rows themselves: minutes_v's rule over one session and a range, so a
// replay or an action's late result leaves minutes equal to minutes_v. The design's
// "tokens_in = tokens_in + excluded.tokens_in" counts a replayed call twice
// and never sees a result that turns ok to 0
// (TestMinutesEqualTheirViewAfterAReplayAndALateResult).
const (
	stMinutesClear = `DELETE FROM minutes WHERE session_id = :s AND minute_at >= :lo AND minute_at < :hi`
	stMinutesFill  = `INSERT INTO minutes (session_id, minute_at, model, tokens_in, tokens_out, thinking, cache_read, cache_write,
   prompts, calls, actions, errors, compactions, context_max)
WITH c AS (SELECT session_id, at / 60000 * 60000 AS minute_at, model,
                  sum(tokens_in) tokens_in, sum(tokens_out) tokens_out, sum(thinking_out) thinking,
                  sum(cache_read) cache_read, sum(cache_5m + cache_1h) cache_write, count(*) calls,
                  max(tokens_in + cache_read + cache_5m + cache_1h) context_max
             FROM calls WHERE session_id = :s AND at >= :lo AND at < :hi GROUP BY 1, 2, 3),
     a AS (SELECT a.session_id, a.at / 60000 * 60000 AS minute_at, c.model, count(*) actions, sum(a.ok = 0) errors
             FROM actions a JOIN calls c ON c.id = a.call_id WHERE a.session_id = :s AND a.at >= :lo AND a.at < :hi GROUP BY 1, 2, 3),
     p AS (SELECT session_id, at / 60000 * 60000 AS minute_at, '' AS model, count(*) prompts
             FROM prompts WHERE session_id = :s AND at >= :lo AND at < :hi GROUP BY 1, 2),
     x AS (SELECT session_id, at / 60000 * 60000 AS minute_at, '' AS model, count(*) compactions
             FROM compactions WHERE session_id = :s AND at >= :lo AND at < :hi GROUP BY 1, 2),
     k AS (SELECT session_id, minute_at, model FROM c UNION SELECT session_id, minute_at, model FROM a
           UNION SELECT session_id, minute_at, model FROM p UNION SELECT session_id, minute_at, model FROM x)
SELECT k.session_id, k.minute_at, k.model,
       coalesce(c.tokens_in, 0), coalesce(c.tokens_out, 0), coalesce(c.thinking, 0),
       coalesce(c.cache_read, 0), coalesce(c.cache_write, 0),
       coalesce(p.prompts, 0), coalesce(c.calls, 0), coalesce(a.actions, 0), coalesce(a.errors, 0),
       coalesce(x.compactions, 0), coalesce(c.context_max, 0)
  FROM k LEFT JOIN c USING (session_id, minute_at, model) LEFT JOIN a USING (session_id, minute_at, model)
         LEFT JOIN p USING (session_id, minute_at, model) LEFT JOIN x USING (session_id, minute_at, model)`
)

// Sweep's and Lag's list: every live source of this machine. sources is a
// row per file, thousands, never a fact table.
const (
	stSourcesLive      = `SELECT id, dev, ino, path, "offset", last_read_at FROM sources WHERE machine = :machine AND gone_at IS NULL`
	stSourcesLiveFirst = `SELECT dev, ino, "offset", first_read_at, last_read_at, kind FROM sources WHERE machine = :machine AND gone_at IS NULL`
)

// The read side.
const (
	stResume = `SELECT s.id, s."offset", s.head_len, s.head_sum, k.format, k.state
  FROM sources s LEFT JOIN checkpoints k ON k.source_id = s.id
 WHERE s.machine = :machine AND s.dev = :dev AND s.ino = :ino AND s.gone_at IS NULL`
	stDataVersion = `PRAGMA data_version`

	// A source's Past: what the view's File holds of the bytes the
	// index read, from its rows, each as fact.Fold says. The main thread's
	// actions are those whose call is not a sidechain's. CROSS JOIN keeps
	// the source's calls the outer loop: with stats from when messages was
	// small, the planner read every message for each file.
	stPastMinutes = `WITH c AS (SELECT at / 60000 AS m, tokens_in, tokens_out, cache_read, cache_5m + cache_1h AS cw, sidechain,
                  tokens_in + cache_read + cache_5m + cache_1h AS ctx,
                  row_number() OVER (PARTITION BY at / 60000, sidechain ORDER BY at_offset DESC) AS rn
             FROM calls WHERE source_id = :s),
     cm AS (SELECT m, sum(tokens_in) i, sum(tokens_out) o, sum(cache_read) r, sum(cw) w, sum(sidechain = 0) replies,
                   max(CASE WHEN sidechain = 0 AND rn = 1 THEN ctx END) ctx
              FROM c GROUP BY m),
     a AS (SELECT a.at / 60000 AS m, a.ended_at / 60000 AS e, a.ok FROM calls c CROSS JOIN actions a ON a.call_id = c.id
            WHERE c.source_id = :s AND a.source_id = :s AND c.sidechain = 0),
     t AS (SELECT m, count(*) tools FROM a GROUP BY m),
     x AS (SELECT e AS m, count(*) errors FROM a WHERE ok = 0 GROUP BY e),
     p AS (SELECT at / 60000 AS m, count(*) turns FROM prompts WHERE source_id = :s GROUP BY 1),
     k AS (SELECT m FROM cm UNION SELECT m FROM t UNION SELECT m FROM x UNION SELECT m FROM p)
SELECT k.m, coalesce(p.turns, 0), coalesce(cm.replies, 0), coalesce(t.tools, 0), coalesce(x.errors, 0),
       coalesce(cm.i, 0), coalesce(cm.o, 0), coalesce(cm.r, 0), coalesce(cm.w, 0), cm.ctx
  FROM k LEFT JOIN cm USING (m) LEFT JOIN t USING (m) LEFT JOIN x USING (m) LEFT JOIN p USING (m) ORDER BY k.m`
	stPastSteps = `SELECT id, at, tool, target, ok, ended_at FROM (
  SELECT a.id, a.at, a.tool, a.target, a.ok, a.ended_at, a.at_offset, a.rowid AS r
    FROM calls c CROSS JOIN actions a ON a.call_id = c.id
   WHERE c.source_id = :s AND a.source_id = :s AND c.sidechain = 0 ORDER BY a.at_offset DESC, a.rowid DESC LIMIT :n)
 ORDER BY at_offset, r`
	stPastSent = `SELECT action_id, to_name, summary, text_sum, msg_id, ok, line_bytes, at, at_offset FROM (
  SELECT m.action_id, m.to_name, m.summary, m.text_sum, m.msg_id, m.ok, m.line_bytes, a.at, a.at_offset, a.rowid AS r
    FROM calls c CROSS JOIN actions a ON a.call_id = c.id CROSS JOIN messages m ON m.action_id = a.id
   WHERE c.source_id = :s AND a.source_id = :s AND c.sidechain = 0 ORDER BY a.at_offset DESC, a.rowid DESC LIMIT :n)
 ORDER BY at_offset, r`
	stPastReceived = `SELECT session_id, from_name, text_sum, msg_id, seq, at, line_bytes, at_offset FROM (
  SELECT * FROM received WHERE source_id = :s ORDER BY at_offset DESC, seq DESC LIMIT :n) ORDER BY at_offset, seq`
	stPastCompactions = `SELECT at FROM compactions WHERE source_id = :s ORDER BY at_offset`
	stPastStarts      = `SELECT at FROM starts WHERE source_id = :s ORDER BY at_offset`
	stPastMCP         = `SELECT a.at / 3600000 * 3600000, a.tool, count(*), sum(a.ok = 0), max(a.at)
  FROM calls c CROSS JOIN actions a ON a.call_id = c.id
 WHERE c.source_id = :s AND a.source_id = :s AND c.sidechain = 0 AND a.mcp_server IS NOT NULL
 GROUP BY 1, 2 ORDER BY 1, 2`
	stPastBackgrounds = `SELECT action_id, session_id, kind, what, status, task_id, at, ended_at, tokens, async, at_offset
  FROM backgrounds WHERE source_id = :s ORDER BY at_offset, rowid`

	// Latest: each session's last hook event of the kinds asked for, every
	// kind when none are, one row each even when two share a millisecond,
	// and whether an event of the after kinds came later; one prepared
	// statement for any number of sessions.
	stLatest = `SELECT l.session, l.kind, coalesce(l.detail, ''), l.at,
       EXISTS (SELECT 1 FROM events a WHERE a.session = l.session AND a.kind IN (SELECT value FROM json_each(:after))
                  AND a.at >= l.at AND (a.at > l.at OR a.at_offset > l.at_offset)) AS after
  FROM (SELECT e.session, e.kind, e.detail, e.at, e.at_offset,
               row_number() OVER (PARTITION BY e.session ORDER BY e.at DESC, e.at_offset DESC) AS rn
          FROM events e WHERE e.session IN (SELECT value FROM json_each(:sessions))
           AND (json_array_length(:kinds) = 0 OR e.kind IN (SELECT value FROM json_each(:kinds)))) l
 WHERE l.rn = 1`

	// LatestAt, each of a project's agents' last event of the kinds asked at
	// or before :at, from :from on, read through events_by_at, and whether
	// one of :after's came later in its session by :at.
	stLatestAt = `SELECT l.agent, l.session, l.kind, coalesce(l.detail, ''), l.at,
       EXISTS (SELECT 1 FROM events a WHERE a.session = l.session AND a.kind IN (SELECT value FROM json_each(:after))
                  AND a.at >= l.at AND a.at <= :at AND (a.at > l.at OR a.at_offset > l.at_offset)) AS after
  FROM (SELECT e.agent, e.session, e.kind, e.detail, e.at, e.at_offset,
               row_number() OVER (PARTITION BY e.agent ORDER BY e.at DESC, e.at_offset DESC) AS rn
          FROM events e WHERE e.at >= :from AND e.at <= :at AND e.project = :project
           AND e.agent IN (SELECT value FROM json_each(:agents))
           AND (json_array_length(:kinds) = 0 OR e.kind IN (SELECT value FROM json_each(:kinds)))) l
 WHERE l.rn = 1`

	// Usage, the history's shape: one row per bucket, session and model, from
	// minutes; the caller folds sessions into the groups it asked for.
	stUsage = `SELECT coalesce(s.project, ''), coalesce(s.agent, ''), m.session_id,
       CASE WHEN :bucket = 0 THEN 0 ELSE m.minute_at / :bucket * :bucket END AS bucket_at, m.model,
       sum(m.tokens_in), sum(m.tokens_out), sum(m.thinking), sum(m.cache_read), sum(m.cache_write),
       sum(m.prompts), sum(m.calls), sum(m.actions), sum(m.errors), sum(m.compactions), max(m.context_max), max(m.minute_at)
  FROM minutes m JOIN sessions s ON s.id = m.session_id
 WHERE m.minute_at >= :from AND m.minute_at < :to
   AND (:project = '' OR s.project = :project) AND (:agent = '' OR s.agent = :agent)
   AND (:session = '' OR m.session_id = :session) AND (:model = '' OR m.model = :model)
 GROUP BY 1, 2, 3, 4, 5`

	// UsageSplit: the cache write split by its two lives, and the cost, per
	// the same groups, from the calls: minutes keep one cache_write.
	stUsageCalls = `SELECT c.session_id,
       CASE WHEN :bucket = 0 THEN 0 ELSE c.at / :bucket * :bucket END AS bucket_at, c.model,
       sum(c.cache_5m), sum(c.cache_1h), sum(k.cost), sum(NOT k.priced), max(c.at)
  FROM calls c JOIN call_cost_v k ON k.call_id = c.id JOIN sessions s ON s.id = c.session_id
 WHERE c.at >= :from AND c.at < :to
   AND (:project = '' OR s.project = :project) AND (:agent = '' OR s.agent = :agent)
   AND (:session = '' OR c.session_id = :session) AND (:model = '' OR c.model = :model)
 GROUP BY 1, 2, 3`

	// Roots: each subagent session's top-level session, to fold it into.
	stRoots = `WITH RECURSIVE up (id, root, depth) AS (
  SELECT id, parent_session_id, 1 FROM sessions WHERE parent_session_id IS NOT NULL
  UNION ALL
  SELECT u.id, p.parent_session_id, u.depth + 1 FROM up u JOIN sessions p ON p.id = u.root
   WHERE p.parent_session_id IS NOT NULL AND u.depth < 8)
SELECT u.id, u.root, coalesce(r.project, ''), coalesce(r.agent, '') FROM up u JOIN sessions r ON r.id = u.root
 WHERE r.parent_session_id IS NULL`

	// Sessions: each with its newest call's model and context, by its seq.
	stSessions = `SELECT s.id, s.machine, s.kind, coalesce(s.parent_session_id, ''), coalesce(s.project, ''), coalesce(s.agent, ''),
       s.started_at, s.ended_at, coalesce(s."end", ''),
       c.at, coalesce(c.model, ''), c.tokens_in + c.cache_read + c.cache_5m + c.cache_1h
  FROM sessions s LEFT JOIN calls c ON c.session_id = s.id
   AND c.seq = (SELECT max(seq) FROM calls WHERE session_id = s.id)
 WHERE (:project = '' OR s.project = :project) AND (:agent = '' OR s.agent = :agent)
   AND (:ids = '[]' OR s.id IN (SELECT value FROM json_each(:ids)))
   AND (:since = 0 OR coalesce(c.at, s.started_at) >= :since)
 ORDER BY coalesce(c.at, s.started_at) DESC LIMIT :limit`

	// Actions: one session's tool calls in a window, newest first.
	stActions = `SELECT a.id, a.call_id, a.session_id, a.at, a.tool, coalesce(a.mcp_server, ''), coalesce(a.target, ''),
       a.async, a.ok, a.ended_at, a.result_bytes, coalesce(a.spawned_session_id, '')
  FROM actions a WHERE a.session_id = :session AND a.at >= :from AND a.at < :to
 ORDER BY a.at DESC LIMIT :limit`

	// Events: one session's hook events in a window, or every session's.
	stEventsOf = `SELECT session, coalesce(project, ''), coalesce(agent, ''), kind, coalesce(detail, ''), at FROM events
 WHERE session = :session AND at >= :from AND at < :to ORDER BY at DESC, at_offset DESC LIMIT :limit`
	stEventsAll = `SELECT session, coalesce(project, ''), coalesce(agent, ''), kind, coalesce(detail, ''), at FROM events
 WHERE at >= :from AND at < :to ORDER BY at DESC, at_offset DESC LIMIT :limit`

	// Forge spenders: each agent's calls of the forge's program since a
	// moment, of one project or every one, the REST and the GraphQL ones
	// apart, most calls first (#3586).
	stForgeSpenders = `SELECT project, agent, sum(api = 'rest'), sum(api = 'graphql'), sum(write) FROM forge_calls
 WHERE at >= :since AND (:project = '' OR project = :project)
 GROUP BY project, agent ORDER BY count(*) DESC, project, agent LIMIT :limit`

	// Explain: a fact to its machine, path and offset, by the tables whose
	// key is the fact's own.
	stExplainCall   = `SELECT s.machine, s.path, c.at_offset, s.gone_at FROM calls c JOIN sources s ON s.id = c.source_id WHERE c.id = :key`
	stExplainAction = `SELECT s.machine, s.path, a.at_offset, s.gone_at FROM actions a JOIN sources s ON s.id = a.source_id WHERE a.id = :key`
	stExplainPrompt = `SELECT s.machine, s.path, p.at_offset, s.gone_at FROM prompts p JOIN sources s ON s.id = p.source_id WHERE p.id = :key`
)

// Upkeep, in its delete order: a session's prompts lose the
// actions that delivered them first, then its calls go (cascading to their
// actions and messages), then its prompts, failures, compactions, received
// messages and backgrounds.
const (
	stEventsExpire = `DELETE FROM events WHERE (source_id, at_offset) IN
 (SELECT source_id, at_offset FROM events WHERE at < :cut LIMIT 5000)`
	stForgeCallsExpire = `DELETE FROM forge_calls WHERE (source_id, at_offset) IN
 (SELECT source_id, at_offset FROM forge_calls WHERE at < :cut LIMIT 5000)`
	stOldSessions = `SELECT s.id FROM sessions s
 WHERE EXISTS (SELECT 1 FROM calls WHERE session_id = s.id)
   AND (SELECT max(at) FROM calls WHERE session_id = s.id) < :cut LIMIT 100`
	stUnlinkPrompts = `UPDATE prompts SET from_action_id = NULL
 WHERE from_action_id IN (SELECT id FROM actions WHERE session_id = :s LIMIT 5000)`
	stDropCalls = `DELETE FROM calls WHERE id IN (SELECT id FROM calls WHERE session_id = :s LIMIT 5000)`
	// session_id is named in the outer delete too: on stats from when prompts was
	// small, the planner scanned the table to find the rowids.
	stDropPrompts     = `DELETE FROM prompts WHERE session_id = :s AND rowid IN (SELECT rowid FROM prompts WHERE session_id = :s LIMIT 5000)`
	stDropFailures    = `DELETE FROM failures WHERE (source_id, at_offset) IN (SELECT source_id, at_offset FROM failures WHERE session_id = :s LIMIT 5000)`
	stDropCompactions = `DELETE FROM compactions WHERE (source_id, at_offset) IN (SELECT source_id, at_offset FROM compactions WHERE session_id = :s LIMIT 5000)`
	stDropReceived    = `DELETE FROM received WHERE (source_id, at_offset, seq) IN (SELECT source_id, at_offset, seq FROM received WHERE session_id = :s LIMIT 5000)`
	stDropBackgrounds = `DELETE FROM backgrounds WHERE action_id IN (SELECT action_id FROM backgrounds WHERE session_id = :s LIMIT 5000)`
	stDropSwept       = `DELETE FROM checkpoints WHERE source_id IN (SELECT id FROM sources WHERE gone_at IS NOT NULL)`
)
