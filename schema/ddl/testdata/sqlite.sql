CREATE TABLE IF NOT EXISTS agent_state (
  project TEXT NOT NULL,
  agent TEXT NOT NULL,
  machine TEXT NOT NULL,
  state TEXT NOT NULL CHECK (state IN ('running', 'parked', 'stopped')),
  session_id TEXT,
  launcher TEXT NOT NULL,
  since INTEGER NOT NULL,
  seen_at INTEGER NOT NULL,
  wake_at INTEGER,
  PRIMARY KEY (project, agent),
  FOREIGN KEY (machine) REFERENCES machines (machine) DEFERRABLE INITIALLY DEFERRED,
  FOREIGN KEY (session_id) REFERENCES sessions (id) DEFERRABLE INITIALLY DEFERRED
) STRICT, WITHOUT ROWID;
CREATE TABLE IF NOT EXISTS agent_versions (
  machine TEXT NOT NULL,
  project TEXT NOT NULL,
  agent TEXT NOT NULL,
  from_at INTEGER NOT NULL,
  to_at INTEGER,
  kind TEXT,
  team TEXT,
  reports_to TEXT,
  runtime TEXT,
  model TEXT,
  effort TEXT,
  account TEXT,
  config_version_id TEXT,
  native TEXT,
  PRIMARY KEY (machine, project, agent, from_at),
  FOREIGN KEY (machine) REFERENCES machines (machine) DEFERRABLE INITIALLY DEFERRED,
  FOREIGN KEY (config_version_id) REFERENCES config_versions (id) DEFERRABLE INITIALLY DEFERRED
) STRICT, WITHOUT ROWID;
CREATE TABLE IF NOT EXISTS anchors (
  machine TEXT NOT NULL,
  anchored_at INTEGER NOT NULL,
  seq INTEGER NOT NULL,
  hash BLOB NOT NULL,
  anchor_kind TEXT NOT NULL,
  receipt_pointer TEXT,
  reason TEXT CHECK ((reason IS NULL) = (receipt_pointer IS NOT NULL)),
  PRIMARY KEY (machine, anchored_at),
  FOREIGN KEY (machine) REFERENCES machines (machine) DEFERRABLE INITIALLY DEFERRED
) STRICT, WITHOUT ROWID;
CREATE TABLE IF NOT EXISTS api_calls (
  id TEXT NOT NULL,
  step_id TEXT,
  session_id TEXT NOT NULL,
  seq INTEGER NOT NULL,
  at INTEGER NOT NULL,
  model TEXT,
  requested_model TEXT,
  effort TEXT,
  stop_reason TEXT,
  duration_ms INTEGER,
  tokens_in INTEGER,
  tokens_out INTEGER,
  reasoning_out INTEGER,
  cache_read INTEGER,
  cache_write INTEGER,
  native TEXT,
  vendor_units TEXT,
  billing_basis TEXT,
  machine TEXT NOT NULL,
  endpoint TEXT,
  source_id INTEGER NOT NULL,
  at_offset INTEGER NOT NULL,
  disputed INTEGER NOT NULL DEFAULT 0 CHECK (disputed IN (0, 1)),
  PRIMARY KEY (id),
  FOREIGN KEY (step_id) REFERENCES steps (id) DEFERRABLE INITIALLY DEFERRED,
  FOREIGN KEY (source_id) REFERENCES sources (id) DEFERRABLE INITIALLY DEFERRED
) STRICT;
CREATE TABLE IF NOT EXISTS artifacts (
  id TEXT NOT NULL,
  run_id TEXT,
  session_id TEXT,
  kind TEXT NOT NULL,
  external_system TEXT,
  external_id TEXT,
  external_version TEXT,
  digest TEXT,
  pointer TEXT,
  at INTEGER NOT NULL,
  class TEXT NOT NULL DEFAULT 'full' CHECK (class IN ('full', 'redacted', 'hash', 'pointer')),
  source_id INTEGER NOT NULL,
  at_offset INTEGER NOT NULL,
  native TEXT,
  disputed INTEGER NOT NULL DEFAULT 0 CHECK (disputed IN (0, 1)),
  PRIMARY KEY (id),
  FOREIGN KEY (run_id) REFERENCES runs (id) DEFERRABLE INITIALLY DEFERRED,
  FOREIGN KEY (source_id) REFERENCES sources (id) DEFERRABLE INITIALLY DEFERRED
) STRICT;
CREATE TABLE IF NOT EXISTS backgrounds (
  action_id TEXT NOT NULL,
  session_id TEXT,
  kind TEXT NOT NULL CHECK (kind IN ('shell', 'monitor', 'workflow', 'subagent')),
  what TEXT,
  at INTEGER NOT NULL CHECK (at BETWEEN 1000000000000 AND 100000000000000),
  ended_at INTEGER CHECK (ended_at IS NULL OR ended_at >= at),
  status TEXT NOT NULL,
  tokens INTEGER CHECK (tokens IS NULL OR tokens >= 0),
  async INTEGER NOT NULL DEFAULT 0 CHECK (async IN (0, 1)),
  task_id TEXT,
  source_id INTEGER NOT NULL,
  at_offset INTEGER NOT NULL,
  PRIMARY KEY (action_id)
) STRICT;
CREATE TABLE IF NOT EXISTS checkpoints (
  source_id INTEGER NOT NULL,
  format INTEGER NOT NULL,
  state BLOB NOT NULL CHECK (length(state) <= 262144),
  state_sum BLOB NOT NULL,
  PRIMARY KEY (source_id),
  FOREIGN KEY (source_id) REFERENCES sources (id) DEFERRABLE INITIALLY DEFERRED
) STRICT;
CREATE TABLE IF NOT EXISTS ci_waits (
  project TEXT NOT NULL,
  agent TEXT NOT NULL,
  repo TEXT NOT NULL,
  run TEXT NOT NULL,
  ref TEXT NOT NULL,
  since INTEGER NOT NULL,
  until INTEGER NOT NULL,
  created_at INTEGER,
  PRIMARY KEY (project, agent, repo, run, ref)
) STRICT, WITHOUT ROWID;
CREATE TABLE IF NOT EXISTS claims (
  entity_kind TEXT NOT NULL,
  entity_id TEXT NOT NULL,
  field TEXT NOT NULL,
  source_id INTEGER NOT NULL,
  at_offset INTEGER NOT NULL,
  value TEXT NOT NULL,
  confidence TEXT NOT NULL CHECK (confidence IN ('exact', 'derived', 'apportioned', 'declared', 'guessed')),
  at INTEGER NOT NULL,
  PRIMARY KEY (entity_kind, entity_id, field, source_id, at_offset),
  FOREIGN KEY (source_id) REFERENCES sources (id) DEFERRABLE INITIALLY DEFERRED
) STRICT, WITHOUT ROWID;
CREATE TABLE IF NOT EXISTS compactions (
  source_id INTEGER NOT NULL,
  at_offset INTEGER NOT NULL,
  session_id TEXT NOT NULL,
  at INTEGER NOT NULL,
  "trigger" TEXT,
  pre_tokens INTEGER,
  post_tokens INTEGER,
  dropped INTEGER,
  step_id TEXT,
  run_id TEXT,
  PRIMARY KEY (source_id, at_offset),
  FOREIGN KEY (session_id) REFERENCES sessions (id) DEFERRABLE INITIALLY DEFERRED
) STRICT, WITHOUT ROWID;
CREATE TABLE IF NOT EXISTS config_parts (
  config_version_id TEXT NOT NULL,
  part_kind TEXT NOT NULL,
  name TEXT NOT NULL,
  digest TEXT,
  level TEXT,
  mode TEXT,
  value_digest TEXT,
  PRIMARY KEY (config_version_id, part_kind, name),
  FOREIGN KEY (config_version_id) REFERENCES config_versions (id) DEFERRABLE INITIALLY DEFERRED
) STRICT, WITHOUT ROWID;
CREATE TABLE IF NOT EXISTS config_versions (
  id TEXT NOT NULL,
  project TEXT,
  agent TEXT,
  roster_version_id TEXT,
  template_name TEXT,
  template_version TEXT,
  template_digest TEXT,
  runtime TEXT,
  runtime_version TEXT,
  model TEXT,
  effort TEXT,
  skein_version TEXT,
  machine_profile TEXT,
  first_seen_at INTEGER NOT NULL,
  last_seen_at INTEGER NOT NULL,
  stored_at TEXT,
  legacy INTEGER NOT NULL DEFAULT 0 CHECK (legacy IN (0, 1)),
  PRIMARY KEY (id)
) STRICT;
CREATE TABLE IF NOT EXISTS content (
  digest TEXT NOT NULL CHECK (digest GLOB '[0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f]'),
  bytes BLOB NOT NULL CHECK (length(bytes) BETWEEN 1 AND 67108864),
  PRIMARY KEY (digest)
) STRICT;
CREATE TABLE IF NOT EXISTS cost_lines (
  step_id TEXT NOT NULL,
  cause_kind TEXT NOT NULL CHECK (cause_kind IN ('work', 'engine', 'team')),
  cause_ref TEXT NOT NULL DEFAULT '',
  tokens_in INTEGER NOT NULL DEFAULT 0,
  tokens_out INTEGER NOT NULL DEFAULT 0,
  cache_read INTEGER NOT NULL DEFAULT 0,
  cache_write INTEGER NOT NULL DEFAULT 0,
  turns INTEGER NOT NULL DEFAULT 0,
  ms INTEGER NOT NULL DEFAULT 0,
  method TEXT NOT NULL CHECK (method IN ('exact', 'measured', 'apportioned', 'estimated')),
  basis TEXT,
  vendor_units TEXT,
  price_version TEXT,
  cost_usd REAL,
  PRIMARY KEY (step_id, cause_kind, cause_ref),
  FOREIGN KEY (step_id) REFERENCES steps (id) DEFERRABLE INITIALLY DEFERRED
) STRICT, WITHOUT ROWID;
CREATE TABLE IF NOT EXISTS decisions (
  id TEXT NOT NULL,
  run_id TEXT,
  step_id TEXT,
  tool_call_id TEXT,
  kind TEXT NOT NULL CHECK (kind IN ('guard', 'approval', 'answer', 'oversight', 'park', 'stop', 'release')),
  "by" TEXT NOT NULL,
  rule_key TEXT,
  hook_name TEXT,
  outcome TEXT NOT NULL CHECK (outcome IN ('allow', 'deny', 'approve', 'reject', 'answered', 'unread')),
  reason_code TEXT,
  bound_to TEXT,
  asked_at INTEGER,
  decided_at INTEGER,
  source_id INTEGER NOT NULL,
  ledger_machine TEXT,
  ledger_seq INTEGER,
  disputed INTEGER NOT NULL DEFAULT 0 CHECK (disputed IN (0, 1)),
  digest TEXT,
  opinion TEXT,
  PRIMARY KEY (id),
  FOREIGN KEY (run_id) REFERENCES runs (id) DEFERRABLE INITIALLY DEFERRED,
  FOREIGN KEY (tool_call_id) REFERENCES tool_calls (id) DEFERRABLE INITIALLY DEFERRED,
  FOREIGN KEY (ledger_machine, ledger_seq) REFERENCES ledger (machine, seq) DEFERRABLE INITIALLY DEFERRED
) STRICT;
CREATE TABLE IF NOT EXISTS deliveries (
  project TEXT NOT NULL,
  action_id TEXT NOT NULL,
  to_agent TEXT NOT NULL,
  to_machine TEXT,
  state TEXT NOT NULL CHECK (state IN ('waiting', 'delivered', 'held')),
  attempts INTEGER NOT NULL DEFAULT 0 CHECK (attempts >= 0),
  next_try_at INTEGER,
  PRIMARY KEY (project, action_id, to_agent),
  FOREIGN KEY (action_id) REFERENCES messages (action_id) DEFERRABLE INITIALLY DEFERRED,
  FOREIGN KEY (to_machine) REFERENCES machines (machine) DEFERRABLE INITIALLY DEFERRED
) STRICT, WITHOUT ROWID;
CREATE TABLE IF NOT EXISTS engine_runs (
  machine TEXT NOT NULL,
  started_at INTEGER NOT NULL,
  started_by TEXT NOT NULL CHECK (started_by IN ('service', 'hand')),
  last_seen_at INTEGER NOT NULL,
  stopped_at INTEGER,
  stop_reason TEXT CHECK (stop_reason IN ('signal', 'command', 'replaced', 'failed')),
  PRIMARY KEY (machine, started_at),
  FOREIGN KEY (machine) REFERENCES machines (machine) DEFERRABLE INITIALLY DEFERRED
) STRICT, WITHOUT ROWID;
CREATE TABLE IF NOT EXISTS events (
  id TEXT NOT NULL,
  source_id INTEGER,
  at_offset INTEGER,
  at INTEGER NOT NULL,
  session_id TEXT,
  step_id TEXT,
  run_id TEXT,
  project TEXT,
  agent TEXT,
  kind TEXT NOT NULL,
  native TEXT,
  src TEXT NOT NULL,
  hook_name TEXT,
  fields TEXT CHECK (length(fields) <= 8192),
  config_version_id TEXT,
  machine TEXT,
  cwd TEXT,
  start_id TEXT,
  instance_of TEXT,
  runtime TEXT,
  runtime_version TEXT,
  pid INTEGER,
  pid_start TEXT,
  data_digest TEXT,
  data_bytes INTEGER CHECK (data_bytes >= 0),
  PRIMARY KEY (id),
  FOREIGN KEY (run_id) REFERENCES runs (id) DEFERRABLE INITIALLY DEFERRED,
  FOREIGN KEY (step_id) REFERENCES steps (id) DEFERRABLE INITIALLY DEFERRED,
  FOREIGN KEY (source_id) REFERENCES sources (id) DEFERRABLE INITIALLY DEFERRED
) STRICT;
CREATE TABLE IF NOT EXISTS facts (
  seq INTEGER NOT NULL,
  entity TEXT NOT NULL,
  field TEXT NOT NULL,
  value TEXT NOT NULL,
  source TEXT NOT NULL,
  read_at INTEGER NOT NULL,
  PRIMARY KEY (entity, field, source, read_at)
) STRICT, WITHOUT ROWID;
CREATE TABLE IF NOT EXISTS failures (
  source_id INTEGER NOT NULL,
  at_offset INTEGER NOT NULL,
  session_id TEXT NOT NULL,
  at INTEGER NOT NULL,
  kind TEXT NOT NULL CHECK (kind IN ('api_error', 'rate_limit', 'overloaded', 'refused')),
  detail TEXT,
  step_id TEXT,
  run_id TEXT,
  PRIMARY KEY (source_id, at_offset),
  FOREIGN KEY (session_id) REFERENCES sessions (id) DEFERRABLE INITIALLY DEFERRED
) STRICT, WITHOUT ROWID;
CREATE TABLE IF NOT EXISTS fleet_hosts (
  project TEXT NOT NULL,
  machine TEXT NOT NULL,
  role TEXT NOT NULL CHECK (role IN ('orchestrates', 'hosts')),
  skein_version TEXT NOT NULL,
  protocol_version INTEGER NOT NULL CHECK (protocol_version > 0),
  link TEXT NOT NULL CHECK (link IN ('ssh', 'tailnet', 'server')),
  last_seen_at INTEGER NOT NULL,
  PRIMARY KEY (project, machine),
  FOREIGN KEY (machine) REFERENCES machines (machine) DEFERRABLE INITIALLY DEFERRED
) STRICT, WITHOUT ROWID;
CREATE TABLE IF NOT EXISTS fleet_orchestrator (
  project TEXT NOT NULL,
  place TEXT NOT NULL CHECK (place IN ('machine', 'server')),
  machine TEXT,
  since INTEGER NOT NULL,
  handed_from TEXT,
  protocol_version INTEGER NOT NULL CHECK (protocol_version > 0),
  PRIMARY KEY (project),
  FOREIGN KEY (machine) REFERENCES machines (machine) DEFERRABLE INITIALLY DEFERRED,
  FOREIGN KEY (handed_from) REFERENCES machines (machine) DEFERRABLE INITIALLY DEFERRED
) STRICT;
CREATE TABLE IF NOT EXISTS given_approvals (
  project TEXT NOT NULL,
  decision_id TEXT NOT NULL,
  outcome TEXT NOT NULL,
  bound_to TEXT,
  given_at INTEGER NOT NULL,
  PRIMARY KEY (project, decision_id)
) STRICT, WITHOUT ROWID;
CREATE TABLE IF NOT EXISTS given_config (
  project TEXT NOT NULL,
  agent TEXT NOT NULL,
  config_version_id TEXT NOT NULL,
  effective TEXT NOT NULL,
  given_at INTEGER NOT NULL,
  PRIMARY KEY (project, agent)
) STRICT, WITHOUT ROWID;
CREATE TABLE IF NOT EXISTS given_leases (
  project TEXT NOT NULL,
  scope_kind TEXT NOT NULL,
  scope TEXT NOT NULL,
  agent TEXT NOT NULL,
  given_at INTEGER NOT NULL,
  PRIMARY KEY (project, scope_kind, scope)
) STRICT, WITHOUT ROWID;
CREATE TABLE IF NOT EXISTS given_limits (
  project TEXT NOT NULL,
  name TEXT NOT NULL,
  amount INTEGER NOT NULL CHECK (amount >= 0),
  given_at INTEGER NOT NULL,
  PRIMARY KEY (project, name)
) STRICT, WITHOUT ROWID;
CREATE TABLE IF NOT EXISTS given_scopes (
  project TEXT NOT NULL,
  pattern TEXT NOT NULL,
  external_id TEXT NOT NULL,
  scope TEXT NOT NULL,
  given_at INTEGER NOT NULL,
  PRIMARY KEY (project, pattern, external_id)
) STRICT, WITHOUT ROWID;
CREATE TABLE IF NOT EXISTS host_queue (
  project TEXT NOT NULL,
  machine TEXT NOT NULL,
  agent TEXT NOT NULL,
  waits_for TEXT NOT NULL CHECK (waits_for IN ('place', 'memory', 'login')),
  reason TEXT NOT NULL,
  since INTEGER NOT NULL,
  PRIMARY KEY (project, machine, agent)
) STRICT, WITHOUT ROWID;
CREATE TABLE IF NOT EXISTS host_timers (
  project TEXT NOT NULL,
  machine TEXT NOT NULL,
  agent TEXT NOT NULL,
  kind TEXT NOT NULL CHECK (kind IN ('wake', 'park_idle', 'ttl', 'deliver_retry', 'crash_pause', 'cut_off_hold')),
  ref TEXT NOT NULL,
  fires_at INTEGER NOT NULL,
  set_at INTEGER NOT NULL,
  attempts INTEGER NOT NULL DEFAULT 0 CHECK (attempts >= 0),
  PRIMARY KEY (project, machine, agent, kind, ref)
) STRICT, WITHOUT ROWID;
CREATE TABLE IF NOT EXISTS inbox (
  project TEXT NOT NULL,
  machine TEXT NOT NULL,
  agent TEXT NOT NULL,
  id TEXT NOT NULL,
  from_agent TEXT NOT NULL,
  text TEXT NOT NULL,
  quiet INTEGER NOT NULL DEFAULT 0 CHECK (quiet IN (0, 1)),
  ticket TEXT,
  seen TEXT,
  hold TEXT,
  seq INTEGER NOT NULL,
  at INTEGER NOT NULL,
  handed_at INTEGER,
  taken_at INTEGER,
  dropped_why TEXT,
  PRIMARY KEY (project, machine, agent, id)
) STRICT, WITHOUT ROWID;
CREATE TABLE IF NOT EXISTS incidents (
  id TEXT NOT NULL,
  kind TEXT NOT NULL,
  severity TEXT NOT NULL,
  status TEXT NOT NULL CHECK (status IN ('candidate', 'confirmed', 'dismissed')),
  run_id TEXT,
  decision_ids TEXT,
  event_ids TEXT,
  detected_at INTEGER NOT NULL,
  confirmed_by TEXT,
  confirmed_at INTEGER,
  reason TEXT,
  classified_major_at INTEGER,
  initial_due_at INTEGER,
  initial_sent_at INTEGER,
  intermediate_due_at INTEGER,
  intermediate_sent_at INTEGER,
  final_due_at INTEGER,
  final_sent_at INTEGER,
  PRIMARY KEY (id)
) STRICT;
CREATE TABLE IF NOT EXISTS job_runs (
  machine TEXT NOT NULL,
  job TEXT NOT NULL,
  slot INTEGER NOT NULL CHECK (slot >= 0),
  started_at INTEGER NOT NULL,
  queued_at INTEGER NOT NULL CHECK (queued_at <= started_at),
  ended_at INTEGER CHECK (ended_at >= started_at),
  exit INTEGER,
  project TEXT,
  agent TEXT,
  kind TEXT,
  priority INTEGER NOT NULL,
  command TEXT NOT NULL,
  load_start REAL CHECK (load_start >= 0),
  load_end REAL CHECK (load_end >= 0),
  pressure_start TEXT,
  pressure_end TEXT,
  PRIMARY KEY (machine, job, slot, started_at),
  FOREIGN KEY (machine) REFERENCES machines (machine) DEFERRABLE INITIALLY DEFERRED
) STRICT, WITHOUT ROWID;
CREATE TABLE IF NOT EXISTS job_takes (
  source_id INTEGER NOT NULL,
  at_offset INTEGER NOT NULL,
  project TEXT,
  "by" TEXT,
  job TEXT NOT NULL,
  command TEXT NOT NULL,
  started_at INTEGER NOT NULL CHECK (started_at BETWEEN 1000000000000 AND 100000000000000),
  ended_at INTEGER NOT NULL CHECK (ended_at >= started_at),
  waited_s INTEGER NOT NULL CHECK (waited_s >= 0),
  PRIMARY KEY (source_id, at_offset)
) STRICT, WITHOUT ROWID;
CREATE TABLE IF NOT EXISTS leases (
  project TEXT NOT NULL,
  scope_kind TEXT NOT NULL,
  scope TEXT NOT NULL,
  from_at INTEGER NOT NULL,
  agent TEXT NOT NULL,
  run_id TEXT,
  to_at INTEGER,
  released_by TEXT,
  PRIMARY KEY (project, scope_kind, scope, from_at),
  FOREIGN KEY (run_id) REFERENCES runs (id) DEFERRABLE INITIALLY DEFERRED
) STRICT, WITHOUT ROWID;
CREATE TABLE IF NOT EXISTS ledger (
  machine TEXT NOT NULL,
  seq INTEGER NOT NULL,
  at INTEGER NOT NULL,
  project TEXT,
  agent TEXT,
  run_id TEXT,
  "action" TEXT NOT NULL,
  reason TEXT,
  "by" TEXT,
  config_version_id TEXT,
  payload_digest BLOB,
  prev_hash BLOB,
  hash BLOB,
  class TEXT NOT NULL DEFAULT 'full' CHECK (class IN ('full', 'redacted', 'hash', 'pointer')),
  region TEXT,
  tenant TEXT,
  source_id INTEGER,
  at_offset INTEGER,
  PRIMARY KEY (machine, seq),
  FOREIGN KEY (machine) REFERENCES machines (machine) DEFERRABLE INITIALLY DEFERRED,
  FOREIGN KEY (config_version_id) REFERENCES config_versions (id) DEFERRABLE INITIALLY DEFERRED
) STRICT, WITHOUT ROWID;
CREATE TABLE IF NOT EXISTS links (
  entity_kind TEXT NOT NULL,
  entity_id TEXT NOT NULL,
  system TEXT NOT NULL,
  external_id TEXT NOT NULL,
  relation TEXT NOT NULL CHECK (relation IN ('worked_on', 'opened', 'merged', 'ran', 'deployed', 'reviewed', 'commented')),
  at INTEGER NOT NULL,
  external_version TEXT,
  source_id INTEGER NOT NULL,
  PRIMARY KEY (entity_kind, entity_id, system, external_id)
) STRICT, WITHOUT ROWID;
CREATE TABLE IF NOT EXISTS machine_room (
  machine TEXT NOT NULL,
  resource TEXT NOT NULL CHECK (resource IN ('memory', 'job_slot', 'login')),
  holder TEXT NOT NULL,
  project TEXT,
  amount INTEGER NOT NULL CHECK (amount >= 0),
  since INTEGER NOT NULL,
  PRIMARY KEY (machine, resource, holder),
  FOREIGN KEY (machine) REFERENCES machines (machine) DEFERRABLE INITIALLY DEFERRED
) STRICT, WITHOUT ROWID;
CREATE TABLE IF NOT EXISTS machines (
  machine TEXT NOT NULL,
  region TEXT,
  tenant TEXT,
  first_seen_at INTEGER NOT NULL,
  last_seen_at INTEGER NOT NULL,
  declared TEXT,
  PRIMARY KEY (machine)
) STRICT;
CREATE TABLE IF NOT EXISTS messages (
  action_id TEXT NOT NULL,
  from_session_id TEXT,
  to_session_id TEXT,
  to_channel TEXT,
  delivered_at INTEGER,
  answered_at INTEGER,
  bytes INTEGER NOT NULL CHECK (bytes >= 0),
  held INTEGER NOT NULL DEFAULT 0 CHECK (held IN (0, 1)),
  thread TEXT,
  native TEXT,
  PRIMARY KEY (action_id),
  FOREIGN KEY (from_session_id) REFERENCES sessions (id) DEFERRABLE INITIALLY DEFERRED,
  FOREIGN KEY (action_id) REFERENCES tool_calls (id) DEFERRABLE INITIALLY DEFERRED
) STRICT;
CREATE TABLE IF NOT EXISTS meta (
  "key" TEXT NOT NULL,
  value TEXT NOT NULL,
  PRIMARY KEY ("key")
) STRICT;
CREATE TABLE IF NOT EXISTS notices (
  project TEXT NOT NULL,
  ask TEXT NOT NULL,
  step INTEGER NOT NULL CHECK (step >= 0),
  channel TEXT NOT NULL,
  recipient TEXT NOT NULL,
  kind TEXT NOT NULL CHECK (kind IN ('info', 'ask', 'approval')),
  agent TEXT NOT NULL,
  line TEXT NOT NULL,
  state TEXT NOT NULL CHECK (state IN ('held', 'sent', 'failed', 'cut', 'closed')),
  due_at INTEGER NOT NULL,
  sent_at INTEGER,
  closed_at INTEGER,
  created_at INTEGER NOT NULL,
  attempts INTEGER NOT NULL CHECK (attempts >= 0),
  last_error TEXT,
  tried_at INTEGER,
  failing_since INTEGER,
  PRIMARY KEY (project, ask, step, channel, recipient)
) STRICT, WITHOUT ROWID;
CREATE TABLE IF NOT EXISTS now_lines (
  source_id INTEGER NOT NULL,
  at_offset INTEGER NOT NULL,
  at INTEGER NOT NULL CHECK (at BETWEEN 1000000000000 AND 100000000000000),
  project TEXT NOT NULL,
  agent TEXT NOT NULL,
  ticket TEXT,
  PRIMARY KEY (source_id, at_offset)
) STRICT, WITHOUT ROWID;
CREATE TABLE IF NOT EXISTS now_work (
  session_id TEXT NOT NULL,
  project TEXT NOT NULL,
  agent TEXT NOT NULL,
  from_at INTEGER NOT NULL CHECK (from_at BETWEEN 1000000000000 AND 100000000000000),
  to_at INTEGER CHECK (to_at IS NULL OR to_at >= from_at),
  ticket TEXT NOT NULL,
  source_id INTEGER NOT NULL,
  at_offset INTEGER NOT NULL,
  PRIMARY KEY (session_id, source_id, at_offset)
) STRICT, WITHOUT ROWID;
CREATE TABLE IF NOT EXISTS outbox (
  project TEXT NOT NULL,
  id TEXT NOT NULL,
  machine TEXT NOT NULL,
  from_agent TEXT NOT NULL,
  to_agent TEXT NOT NULL,
  text TEXT NOT NULL,
  thread TEXT,
  ticket TEXT,
  at INTEGER NOT NULL,
  PRIMARY KEY (project, id),
  FOREIGN KEY (machine) REFERENCES machines (machine) DEFERRABLE INITIALLY DEFERRED
) STRICT, WITHOUT ROWID;
CREATE TABLE IF NOT EXISTS outcomes (
  ticket TEXT NOT NULL,
  at INTEGER NOT NULL CHECK (at BETWEEN 1000000000000 AND 100000000000000),
  kind TEXT NOT NULL CHECK (kind IN ('pr_opened', 'refused', 'proven', 'failed_gate', 'merged', 'reverted', 'closed_unmerged')),
  ref TEXT NOT NULL DEFAULT '',
  machine TEXT NOT NULL,
  source_id INTEGER NOT NULL,
  at_offset INTEGER NOT NULL,
  PRIMARY KEY (ticket, at, kind, ref)
) STRICT, WITHOUT ROWID;
CREATE TABLE IF NOT EXISTS prices (
  model TEXT NOT NULL,
  from_day TEXT NOT NULL CHECK (from_day GLOB '[0-9][0-9][0-9][0-9]-[0-9][0-9]-[0-9][0-9]'),
  currency TEXT NOT NULL DEFAULT 'USD',
  per_mtok_in REAL,
  per_mtok_out REAL,
  per_mtok_cache_read REAL,
  per_mtok_cache_5m REAL,
  per_mtok_cache_1h REAL,
  per_mtok_in_long REAL,
  per_mtok_out_long REAL,
  per_search REAL,
  version TEXT,
  PRIMARY KEY (model, from_day)
) STRICT, WITHOUT ROWID;
CREATE TABLE IF NOT EXISTS proofs (
  id TEXT NOT NULL,
  run_id TEXT,
  artifact_id TEXT,
  tree_digest TEXT,
  claim TEXT NOT NULL,
  verdict TEXT NOT NULL,
  checker_kind TEXT NOT NULL CHECK (checker_kind IN ('agent', 'ci', 'rule', 'person', 'holdout')),
  checker_id TEXT,
  checker_config_version_id TEXT,
  independent INTEGER NOT NULL DEFAULT 0 CHECK (independent IN (0, 1)),
  evidence_pointer TEXT,
  at INTEGER NOT NULL,
  source_id INTEGER NOT NULL,
  disputed INTEGER NOT NULL DEFAULT 0 CHECK (disputed IN (0, 1)),
  PRIMARY KEY (id),
  FOREIGN KEY (run_id) REFERENCES runs (id) DEFERRABLE INITIALLY DEFERRED,
  FOREIGN KEY (artifact_id) REFERENCES artifacts (id) DEFERRABLE INITIALLY DEFERRED,
  FOREIGN KEY (source_id) REFERENCES sources (id) DEFERRABLE INITIALLY DEFERRED
) STRICT;
CREATE TABLE IF NOT EXISTS queue (
  project TEXT NOT NULL,
  seq INTEGER NOT NULL CHECK (seq >= 0),
  "action" TEXT NOT NULL CHECK ("action" IN ('start', 'wake', 'park', 'send')),
  agent TEXT NOT NULL,
  work_item TEXT,
  machine TEXT,
  not_before INTEGER,
  state TEXT NOT NULL CHECK (state IN ('waiting', 'held', 'sent', 'done')),
  attempts INTEGER NOT NULL DEFAULT 0 CHECK (attempts >= 0),
  created_at INTEGER NOT NULL,
  PRIMARY KEY (project, seq),
  FOREIGN KEY (machine) REFERENCES machines (machine) DEFERRABLE INITIALLY DEFERRED
) STRICT, WITHOUT ROWID;
CREATE TABLE IF NOT EXISTS received (
  source_id INTEGER NOT NULL,
  at_offset INTEGER NOT NULL,
  seq INTEGER NOT NULL CHECK (seq >= 0),
  session_id TEXT,
  at INTEGER NOT NULL CHECK (at BETWEEN 1000000000000 AND 100000000000000),
  from_name TEXT,
  text_sum TEXT,
  msg_id TEXT,
  line_bytes INTEGER NOT NULL CHECK (line_bytes > 0),
  PRIMARY KEY (source_id, at_offset, seq)
) STRICT, WITHOUT ROWID;
CREATE TABLE IF NOT EXISTS runs (
  id TEXT NOT NULL,
  project TEXT NOT NULL,
  agent TEXT NOT NULL,
  machine TEXT NOT NULL,
  work_item TEXT,
  config_version_id TEXT NOT NULL,
  started_at INTEGER NOT NULL,
  ended_at INTEGER,
  outcome_kind TEXT,
  outcome_ref TEXT,
  interventions INTEGER NOT NULL DEFAULT 0,
  level TEXT,
  scope TEXT,
  start_reason TEXT,
  tenant TEXT,
  region TEXT,
  disputed INTEGER NOT NULL DEFAULT 0 CHECK (disputed IN (0, 1)),
  legacy INTEGER NOT NULL DEFAULT 0 CHECK (legacy IN (0, 1)),
  PRIMARY KEY (id),
  FOREIGN KEY (config_version_id) REFERENCES config_versions (id) DEFERRABLE INITIALLY DEFERRED
) STRICT;
CREATE TABLE IF NOT EXISTS sends (
  project TEXT NOT NULL,
  agent TEXT NOT NULL,
  receiver TEXT NOT NULL,
  sent_at INTEGER NOT NULL,
  PRIMARY KEY (project, agent, receiver, sent_at)
) STRICT, WITHOUT ROWID;
CREATE TABLE IF NOT EXISTS session_totals (
  session_id TEXT NOT NULL,
  model TEXT NOT NULL,
  tokens_in INTEGER NOT NULL,
  tokens_out INTEGER NOT NULL,
  thinking INTEGER NOT NULL,
  cache_read INTEGER NOT NULL,
  cache_write INTEGER NOT NULL,
  web_searches INTEGER NOT NULL,
  cost_usd REAL,
  lines_added INTEGER,
  lines_removed INTEGER,
  api_ms INTEGER,
  api_ms_no_retry INTEGER,
  tool_ms INTEGER,
  at INTEGER NOT NULL,
  source_id INTEGER NOT NULL,
  at_offset INTEGER NOT NULL,
  PRIMARY KEY (session_id, model)
) STRICT, WITHOUT ROWID;
CREATE TABLE IF NOT EXISTS sessions (
  id TEXT NOT NULL,
  machine TEXT NOT NULL,
  kind TEXT NOT NULL CHECK (kind IN ('main', 'subagent')),
  parent_session_id TEXT,
  project TEXT,
  agent TEXT,
  runtime TEXT,
  runtime_version TEXT,
  started_at INTEGER NOT NULL,
  ended_at INTEGER,
  "end" TEXT,
  exit INTEGER,
  transcript_path TEXT,
  transcript_digest TEXT,
  source_id INTEGER NOT NULL,
  native TEXT,
  disputed INTEGER NOT NULL DEFAULT 0 CHECK (disputed IN (0, 1)),
  PRIMARY KEY (id),
  FOREIGN KEY (parent_session_id) REFERENCES sessions (id) DEFERRABLE INITIALLY DEFERRED,
  FOREIGN KEY (source_id) REFERENCES sources (id) DEFERRABLE INITIALLY DEFERRED
) STRICT;
CREATE TABLE IF NOT EXISTS source_precedence (
  field TEXT NOT NULL,
  source_kind TEXT NOT NULL,
  rank INTEGER NOT NULL,
  PRIMARY KEY (field, source_kind)
) STRICT, WITHOUT ROWID;
CREATE TABLE IF NOT EXISTS sources (
  id INTEGER NOT NULL,
  machine TEXT NOT NULL,
  kind TEXT NOT NULL,
  plugin TEXT,
  dev INTEGER,
  ino INTEGER,
  cursor TEXT,
  head_len INTEGER CHECK (head_len BETWEEN 0 AND 1024),
  head_sum BLOB,
  path TEXT,
  url_hash TEXT,
  "offset" INTEGER NOT NULL DEFAULT 0 CHECK ("offset" >= 0),
  size INTEGER NOT NULL DEFAULT 0,
  first_read_at INTEGER NOT NULL CHECK (first_read_at BETWEEN 1000000000000 AND 100000000000000),
  last_read_at INTEGER NOT NULL,
  gone_at INTEGER,
  trust TEXT NOT NULL DEFAULT 'primary' CHECK (trust IN ('primary', 'check')),
  refused_offset INTEGER,
  refused_kind TEXT,
  refused_at INTEGER,
  PRIMARY KEY (id),
  FOREIGN KEY (machine) REFERENCES machines (machine) DEFERRABLE INITIALLY DEFERRED
) STRICT;
CREATE TABLE IF NOT EXISTS starts (
  source_id INTEGER NOT NULL,
  at_offset INTEGER NOT NULL,
  at INTEGER NOT NULL CHECK (at BETWEEN 1000000000000 AND 100000000000000),
  PRIMARY KEY (source_id, at_offset)
) STRICT, WITHOUT ROWID;
CREATE TABLE IF NOT EXISTS steps (
  id TEXT NOT NULL,
  session_id TEXT NOT NULL,
  run_id TEXT,
  seq INTEGER NOT NULL,
  started_at INTEGER NOT NULL,
  ended_at INTEGER,
  origin TEXT,
  from_action_id TEXT,
  permission_mode TEXT,
  config_version_id TEXT,
  compacted INTEGER NOT NULL DEFAULT 0 CHECK (compacted IN (0, 1)),
  source_id INTEGER NOT NULL,
  at_offset INTEGER NOT NULL,
  native TEXT,
  disputed INTEGER NOT NULL DEFAULT 0 CHECK (disputed IN (0, 1)),
  PRIMARY KEY (id),
  FOREIGN KEY (config_version_id) REFERENCES config_versions (id) DEFERRABLE INITIALLY DEFERRED,
  FOREIGN KEY (run_id) REFERENCES runs (id) DEFERRABLE INITIALLY DEFERRED,
  FOREIGN KEY (session_id) REFERENCES sessions (id) DEFERRABLE INITIALLY DEFERRED
) STRICT;
CREATE TABLE IF NOT EXISTS timers (
  project TEXT NOT NULL,
  name TEXT NOT NULL,
  every INTEGER,
  fires_at INTEGER NOT NULL,
  "action" TEXT NOT NULL,
  agent TEXT,
  last_fired_at INTEGER,
  PRIMARY KEY (project, name)
) STRICT, WITHOUT ROWID;
CREATE TABLE IF NOT EXISTS tombstones (
  id TEXT NOT NULL,
  entity_kind TEXT NOT NULL,
  entity_id TEXT NOT NULL,
  field TEXT,
  why TEXT NOT NULL,
  "by" TEXT NOT NULL,
  at INTEGER NOT NULL,
  kept TEXT NOT NULL CHECK (kept IN ('digest', 'pointer', 'nothing')),
  ledger_machine TEXT NOT NULL,
  ledger_seq INTEGER NOT NULL,
  PRIMARY KEY (id),
  FOREIGN KEY (ledger_machine, ledger_seq) REFERENCES ledger (machine, seq) DEFERRABLE INITIALLY DEFERRED
) STRICT;
CREATE TABLE IF NOT EXISTS tool_calls (
  id TEXT NOT NULL,
  api_call_id TEXT,
  step_id TEXT,
  session_id TEXT NOT NULL,
  at INTEGER NOT NULL,
  tool TEXT NOT NULL,
  mcp_server TEXT,
  target TEXT,
  target_sum TEXT,
  tagged TEXT,
  ok INTEGER CHECK (ok IN (0, 1)),
  ended_at INTEGER,
  result_bytes INTEGER,
  spawned_session_id TEXT,
  decision_id TEXT,
  source_id INTEGER NOT NULL,
  at_offset INTEGER NOT NULL,
  native TEXT,
  disputed INTEGER NOT NULL DEFAULT 0 CHECK (disputed IN (0, 1)),
  PRIMARY KEY (id),
  FOREIGN KEY (api_call_id) REFERENCES api_calls (id) DEFERRABLE INITIALLY DEFERRED,
  FOREIGN KEY (source_id) REFERENCES sources (id) DEFERRABLE INITIALLY DEFERRED
) STRICT;
CREATE TABLE IF NOT EXISTS tool_kinds (
  tool TEXT NOT NULL,
  kind TEXT NOT NULL CHECK (kind IN ('read', 'write', 'run', 'search', 'web', 'spawn', 'message', 'mcp', 'other')),
  PRIMARY KEY (tool)
) STRICT;
CREATE TABLE IF NOT EXISTS work (
  session_id TEXT NOT NULL,
  how TEXT NOT NULL CHECK (how IN ('dispatch', 'pr-link', 'branch', 'now-line')),
  from_at INTEGER NOT NULL CHECK (from_at BETWEEN 1000000000000 AND 100000000000000),
  to_at INTEGER CHECK (to_at IS NULL OR to_at >= from_at),
  ticket TEXT NOT NULL,
  source_id INTEGER NOT NULL,
  at_offset INTEGER NOT NULL,
  PRIMARY KEY (session_id, how, from_at)
) STRICT, WITHOUT ROWID;
CREATE TABLE IF NOT EXISTS work_items (
  pattern TEXT NOT NULL,
  external_id TEXT NOT NULL,
  source_id INTEGER NOT NULL,
  title_hash TEXT,
  state TEXT,
  scope TEXT,
  questions_open INTEGER,
  acceptance_ids TEXT,
  read_at INTEGER NOT NULL,
  external_version TEXT,
  disputed INTEGER NOT NULL DEFAULT 0 CHECK (disputed IN (0, 1)),
  PRIMARY KEY (pattern, external_id),
  FOREIGN KEY (source_id) REFERENCES sources (id) DEFERRABLE INITIALLY DEFERRED
) STRICT, WITHOUT ROWID;
