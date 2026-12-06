PRAGMA application_id = 1936420401;
PRAGMA user_version = 2007;
PRAGMA auto_vacuum = 2;
PRAGMA journal_mode = wal;
CREATE INDEX actions_by_call    ON actions (call_id);

CREATE INDEX actions_by_session ON actions (session_id, at);

CREATE INDEX actions_by_target  ON actions (session_id, target_sum);

CREATE UNIQUE INDEX agents_open ON agents (machine, project, agent) WHERE to_at IS NULL;

CREATE INDEX backgrounds_by_session ON backgrounds (session_id, at);

CREATE INDEX backgrounds_by_source  ON backgrounds (source_id, at_offset);

CREATE INDEX calls_by_at      ON calls (at);

CREATE INDEX calls_by_prompt   ON calls (prompt_id) WHERE prompt_id IS NOT NULL;

CREATE INDEX calls_by_session ON calls (session_id, at);

CREATE INDEX commits_by_ticket ON commits (ticket);

CREATE INDEX compactions_by_session ON compactions (session_id, at);

CREATE INDEX events_by_at      ON events (at);

CREATE INDEX events_by_session ON events (session, at DESC);

CREATE INDEX events_by_session_kind ON events (session, kind, at);

CREATE INDEX failures_by_session ON failures (session_id, at);

CREATE INDEX forge_calls_by_at ON forge_calls (at);

CREATE INDEX minutes_by_at ON minutes (minute_at);

CREATE INDEX now_lines_by_agent ON now_lines (project, agent, at);

CREATE INDEX now_work_by_agent  ON now_work (project, agent);

CREATE INDEX now_work_by_ticket ON now_work (ticket);

CREATE INDEX prompts_by_action ON prompts (from_action_id) WHERE from_action_id IS NOT NULL;

CREATE INDEX prompts_by_session ON prompts (session_id, at);

CREATE INDEX prompts_by_source ON prompts (source_id, at_offset);

CREATE INDEX received_by_session ON received (session_id, at);

CREATE INDEX sessions_by_agent ON sessions (project, agent, started_at) WHERE agent IS NOT NULL;

CREATE INDEX sessions_by_parent  ON sessions (parent_session_id) WHERE parent_session_id IS NOT NULL;

CREATE INDEX sessions_by_project ON sessions (project, agent);

CREATE INDEX skein_actions_by_agent ON skein_actions (project, agent, at);

CREATE UNIQUE INDEX sources_live ON sources (machine, dev, ino) WHERE gone_at IS NULL;

CREATE UNIQUE INDEX work_open   ON work (session_id, how) WHERE to_at IS NULL;

CREATE INDEX work_ticket ON work (ticket);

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

CREATE TABLE backgrounds (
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
) STRICT;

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

CREATE TABLE checkpoints (
  source_id INTEGER PRIMARY KEY REFERENCES sources (id) ON DELETE CASCADE,
  format    INTEGER NOT NULL,          -- transcript.CheckpointVersion; another is ignored
  state     BLOB    NOT NULL CHECK (length(state) <= 262144),
  state_sum BLOB    NOT NULL           -- saved only when it changed
) STRICT;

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

CREATE TABLE compactions (
  source_id   INTEGER NOT NULL REFERENCES sources (id),
  at_offset   INTEGER NOT NULL,
  session_id  TEXT    NOT NULL REFERENCES sessions (id) DEFERRABLE INITIALLY DEFERRED,
  at          INTEGER NOT NULL CHECK (at BETWEEN 1000000000000 AND 100000000000000),
  trigger     TEXT,                        -- auto, manual, verbatim
  pre_tokens  INTEGER, post_tokens INTEGER, dropped INTEGER,
  PRIMARY KEY (source_id, at_offset)
) STRICT, WITHOUT ROWID;

CREATE TABLE events (
  source_id INTEGER NOT NULL REFERENCES sources (id),
  at_offset INTEGER NOT NULL,
  at        INTEGER NOT NULL CHECK (at BETWEEN 1000000000000 AND 100000000000000),
  session   TEXT    NOT NULL,
  project   TEXT, agent TEXT,              -- what the line said
  kind      TEXT    NOT NULL, detail TEXT,              -- SessionStart, Stop, Notification, ...
  PRIMARY KEY (source_id, at_offset)
) STRICT, WITHOUT ROWID;

CREATE TABLE failures (
  source_id   INTEGER NOT NULL REFERENCES sources (id),
  at_offset   INTEGER NOT NULL,
  session_id  TEXT    NOT NULL REFERENCES sessions (id) DEFERRABLE INITIALLY DEFERRED,
  at          INTEGER NOT NULL CHECK (at BETWEEN 1000000000000 AND 100000000000000),
  kind        TEXT    NOT NULL CHECK (kind IN ('api_error', 'rate_limit', 'overloaded', 'refused')),
  detail      TEXT,                        -- the error's code (server_error), never its text
  PRIMARY KEY (source_id, at_offset)
) STRICT, WITHOUT ROWID;

CREATE TABLE forge_calls (
  source_id INTEGER NOT NULL REFERENCES sources (id),
  at_offset INTEGER NOT NULL,
  at        INTEGER NOT NULL CHECK (at BETWEEN 1000000000000 AND 100000000000000),
  project   TEXT    NOT NULL,
  agent     TEXT    NOT NULL,
  api       TEXT    NOT NULL CHECK (api IN ('rest', 'graphql')),
  write     INTEGER NOT NULL CHECK (write IN (0, 1)),
  PRIMARY KEY (source_id, at_offset)
) STRICT, WITHOUT ROWID;

CREATE TABLE job_takes (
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
) STRICT, WITHOUT ROWID;

CREATE TABLE messages (
  action_id     TEXT PRIMARY KEY REFERENCES actions (id) ON DELETE CASCADE,  -- the sender's SendMessage
  to_session_id TEXT REFERENCES sessions (id) DEFERRABLE INITIALLY DEFERRED,  -- NULL: not delivered, or not ours
  delivered_at  INTEGER,
  bytes         INTEGER NOT NULL CHECK (bytes >= 0)
, to_name TEXT, summary TEXT, text_sum TEXT, msg_id TEXT, ok INTEGER CHECK (ok IS NULL OR ok IN (0, 1)), line_bytes INTEGER CHECK (line_bytes IS NULL OR line_bytes > 0)) STRICT;

CREATE TABLE meta (key TEXT PRIMARY KEY, value TEXT NOT NULL) STRICT;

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

CREATE TABLE now_lines (
  source_id INTEGER NOT NULL REFERENCES sources (id),
  at_offset INTEGER NOT NULL,
  at        INTEGER NOT NULL CHECK (at BETWEEN 1000000000000 AND 100000000000000),
  project   TEXT    NOT NULL,
  agent     TEXT    NOT NULL,
  ticket    TEXT,                          -- 'owner/repo#123'; NULL: it names none
  PRIMARY KEY (source_id, at_offset)
) STRICT, WITHOUT ROWID;

CREATE TABLE now_work (
  session_id TEXT    NOT NULL REFERENCES sessions (id) DEFERRABLE INITIALLY DEFERRED,
  project    TEXT    NOT NULL,
  agent      TEXT    NOT NULL,
  from_at    INTEGER NOT NULL CHECK (from_at BETWEEN 1000000000000 AND 100000000000000),
  to_at      INTEGER CHECK (to_at IS NULL OR to_at >= from_at),
  ticket     TEXT    NOT NULL,
  source_id  INTEGER NOT NULL REFERENCES sources (id), at_offset INTEGER NOT NULL,  -- the NOW line's
  PRIMARY KEY (session_id, source_id, at_offset)
) STRICT, WITHOUT ROWID;

CREATE TABLE outcomes (
  ticket    TEXT    NOT NULL,
  at        INTEGER NOT NULL CHECK (at BETWEEN 1000000000000 AND 100000000000000),
  kind      TEXT    NOT NULL CHECK (kind IN ('pr_opened', 'refused', 'proven', 'failed_gate', 'merged', 'reverted', 'closed_unmerged')),
  ref       TEXT    NOT NULL DEFAULT '',   -- the PR, the commit, the run log's line
  machine   TEXT    NOT NULL,
  source_id INTEGER NOT NULL REFERENCES sources (id), at_offset INTEGER NOT NULL,
  PRIMARY KEY (ticket, at, kind, ref)
) STRICT, WITHOUT ROWID;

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

CREATE TABLE prompts (
  id              TEXT PRIMARY KEY,   -- Claude's promptId
  session_id      TEXT    NOT NULL REFERENCES sessions (id) DEFERRABLE INITIALLY DEFERRED,
  at              INTEGER NOT NULL CHECK (at BETWEEN 1000000000000 AND 100000000000000),
  origin          TEXT    NOT NULL,   -- human, peer, task_notification, scheduled, system, ...
  permission_mode TEXT,               -- the line's permissionMode (B-500, G-451)
  from_action_id  TEXT REFERENCES actions (id) DEFERRABLE INITIALLY DEFERRED,  -- the SendMessage that delivered it
  source_id       INTEGER NOT NULL REFERENCES sources (id), at_offset INTEGER NOT NULL
) STRICT;

CREATE TABLE prs (                        -- from Claude's pr-link lines
  repo       TEXT    NOT NULL, number INTEGER NOT NULL,
  ticket     TEXT,
  session_id TEXT REFERENCES sessions (id) DEFERRABLE INITIALLY DEFERRED,
  opened_at  INTEGER NOT NULL CHECK (opened_at BETWEEN 1000000000000 AND 100000000000000),
  source_id  INTEGER NOT NULL REFERENCES sources (id), at_offset INTEGER NOT NULL,
  PRIMARY KEY (repo, number)
) STRICT, WITHOUT ROWID;

CREATE TABLE received (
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
) STRICT, WITHOUT ROWID;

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

CREATE TABLE starts (
  source_id INTEGER NOT NULL REFERENCES sources (id),
  at_offset INTEGER NOT NULL,
  at        INTEGER NOT NULL CHECK (at BETWEEN 1000000000000 AND 100000000000000),
  PRIMARY KEY (source_id, at_offset)
) STRICT, WITHOUT ROWID;

CREATE TABLE tool_kinds (
  tool TEXT PRIMARY KEY,
  kind TEXT NOT NULL CHECK (kind IN ('read', 'write', 'run', 'search', 'web', 'spawn', 'message', 'mcp', 'other'))
) STRICT;

CREATE TABLE work (
  session_id  TEXT    NOT NULL REFERENCES sessions (id) DEFERRABLE INITIALLY DEFERRED,
  how         TEXT    NOT NULL CHECK (how IN ('dispatch', 'pr-link', 'branch', 'now-line')),
  from_at     INTEGER NOT NULL CHECK (from_at BETWEEN 1000000000000 AND 100000000000000),
  to_at       INTEGER CHECK (to_at IS NULL OR to_at >= from_at),
  ticket      TEXT    NOT NULL,            -- 'owner/repo#123'
  source_id   INTEGER NOT NULL REFERENCES sources (id), at_offset INTEGER NOT NULL,
  PRIMARY KEY (session_id, how, from_at)
) STRICT, WITHOUT ROWID;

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

CREATE VIEW call_cost_v AS
SELECT c.id AS call_id, c.model, c.at, p.from_day IS NOT NULL AS priced, p.currency,
       (c.tokens_in * p.per_mtok_in + c.tokens_out * p.per_mtok_out + c.cache_read * p.per_mtok_cache_read
        + c.cache_5m * p.per_mtok_cache_5m + c.cache_1h * p.per_mtok_cache_1h) / 1e6
        + c.web_searches * coalesce(p.per_search, 0) AS cost
  FROM calls c LEFT JOIN prices p ON p.model = c.model
   AND p.from_day = (SELECT max(from_day) FROM prices WHERE model = c.model AND from_day <= date(c.at / 1000, 'unixepoch'));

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
   AND NOT EXISTS (SELECT 1 FROM now_work x WHERE x.session_id = st.session_id);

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

CREATE VIEW job_nights_v AS
SELECT started_at / 86400000 * 86400000 AS night_at, job, command, count(*) AS takes,
       sum(waited_s) AS waited_s, sum(ended_at - started_at) / 1000 AS held_s
  FROM job_takes GROUP BY started_at / 86400000, job, command;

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

CREATE VIEW now_work_v AS
WITH runs AS (
  SELECT id, project, agent, started_at,
         coalesce(ended_at, lead(started_at) OVER (PARTITION BY project, agent ORDER BY started_at)) AS ended_at
    FROM sessions WHERE agent IS NOT NULL AND kind = 'main'),
lines AS (
  SELECT project, agent, at, ticket, source_id, at_offset,
         lead(at) OVER (PARTITION BY project, agent ORDER BY at, at_offset) AS next_at
    FROM now_lines)
SELECT r.id AS session_id, r.project, r.agent, max(l.at, r.started_at) AS from_at,
       CASE WHEN l.next_at IS NULL THEN r.ended_at WHEN r.ended_at IS NULL THEN l.next_at
            ELSE min(l.next_at, r.ended_at) END AS to_at,
       l.ticket, l.source_id, l.at_offset
  FROM lines l JOIN runs r ON r.project = l.project AND r.agent = l.agent
   AND (r.ended_at IS NULL OR l.at < r.ended_at) AND (l.next_at IS NULL OR l.next_at > r.started_at)
 WHERE l.ticket IS NOT NULL;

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
 WHERE rn = 1;

CREATE VIEW ticket_outcome_v AS
SELECT ticket, kind AS ended, ref, max(at) AS ended_at FROM outcomes GROUP BY ticket;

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
UNION ALL SELECT 'starts', t.source_id || '/' || t.at_offset, s.machine, s.path, t.at_offset, s.gone_at FROM starts t JOIN sources s ON s.id = t.source_id
UNION ALL SELECT 'now_lines', n.agent || '/' || n.at, s.machine, s.path, n.at_offset, s.gone_at FROM now_lines n JOIN sources s ON s.id = n.source_id;

CREATE VIEW work_all_v AS
SELECT session_id, how, from_at, to_at, ticket, source_id, at_offset FROM work
UNION ALL
SELECT session_id, 'now-line', from_at, to_at, ticket, source_id, at_offset FROM now_work;

CREATE VIEW work_v AS
SELECT session_id, from_at, to_at, ticket, how FROM (
  SELECT w.*, row_number() OVER (PARTITION BY session_id, from_at ORDER BY
    CASE how WHEN 'dispatch' THEN 0 WHEN 'pr-link' THEN 1 WHEN 'branch' THEN 2 ELSE 3 END) AS rn
  FROM work_all_v w) WHERE rn = 1;

