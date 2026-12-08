CREATE TABLE agent_state (
  project TEXT NOT NULL,
  agent TEXT NOT NULL,
  machine TEXT NOT NULL,
  state TEXT NOT NULL CHECK (state IN ('running', 'parked', 'stopped')),
  session_id TEXT,
  launcher TEXT NOT NULL,
  since BIGINT NOT NULL,
  seen_at BIGINT NOT NULL,
  wake_at BIGINT,
  PRIMARY KEY (project, agent)
);

CREATE TABLE agent_versions (
  machine TEXT NOT NULL,
  project TEXT NOT NULL,
  agent TEXT NOT NULL,
  from_at BIGINT NOT NULL,
  to_at BIGINT,
  kind TEXT,
  team TEXT,
  reports_to TEXT,
  runtime TEXT,
  model TEXT,
  effort TEXT,
  account TEXT,
  config_version_id TEXT,
  native TEXT,
  PRIMARY KEY (machine, project, agent, from_at)
);

CREATE TABLE anchors (
  machine TEXT NOT NULL,
  anchored_at BIGINT NOT NULL,
  seq BIGINT NOT NULL,
  hash BYTEA NOT NULL,
  anchor_kind TEXT NOT NULL,
  receipt_pointer TEXT,
  reason TEXT CHECK ((reason IS NULL) = (receipt_pointer IS NOT NULL)),
  PRIMARY KEY (machine, anchored_at)
);

CREATE TABLE api_calls (
  id TEXT NOT NULL,
  step_id TEXT,
  session_id TEXT NOT NULL,
  seq BIGINT NOT NULL,
  at BIGINT NOT NULL,
  model TEXT,
  requested_model TEXT,
  effort TEXT,
  stop_reason TEXT,
  duration_ms BIGINT,
  tokens_in BIGINT,
  tokens_out BIGINT,
  reasoning_out BIGINT,
  cache_read BIGINT,
  cache_write BIGINT,
  native TEXT,
  vendor_units TEXT,
  billing_basis TEXT,
  machine TEXT NOT NULL,
  endpoint TEXT,
  source_id BIGINT NOT NULL,
  at_offset BIGINT NOT NULL,
  disputed BIGINT NOT NULL DEFAULT 0 CHECK (disputed IN (0, 1)),
  PRIMARY KEY (id)
);

CREATE TABLE artifacts (
  id TEXT NOT NULL,
  run_id TEXT,
  session_id TEXT,
  kind TEXT NOT NULL,
  external_system TEXT,
  external_id TEXT,
  external_version TEXT,
  digest TEXT,
  pointer TEXT,
  at BIGINT NOT NULL,
  class TEXT NOT NULL DEFAULT 'full' CHECK (class IN ('full', 'redacted', 'hash', 'pointer')),
  source_id BIGINT NOT NULL,
  at_offset BIGINT NOT NULL,
  native TEXT,
  disputed BIGINT NOT NULL DEFAULT 0 CHECK (disputed IN (0, 1)),
  PRIMARY KEY (id)
);

CREATE TABLE backgrounds (
  action_id TEXT NOT NULL,
  session_id TEXT,
  kind TEXT NOT NULL CHECK (kind IN ('shell', 'monitor', 'workflow', 'subagent')),
  what TEXT,
  at BIGINT NOT NULL CHECK (at BETWEEN 1000000000000 AND 100000000000000),
  ended_at BIGINT CHECK (ended_at IS NULL OR ended_at >= at),
  status TEXT NOT NULL,
  tokens BIGINT CHECK (tokens IS NULL OR tokens >= 0),
  async BIGINT NOT NULL DEFAULT 0 CHECK (async IN (0, 1)),
  task_id TEXT,
  source_id BIGINT NOT NULL,
  at_offset BIGINT NOT NULL,
  PRIMARY KEY (action_id)
);

CREATE TABLE checkpoints (
  source_id BIGINT NOT NULL,
  format BIGINT NOT NULL,
  state BYTEA NOT NULL CHECK (length(state) <= 262144),
  state_sum BYTEA NOT NULL,
  PRIMARY KEY (source_id)
);

CREATE TABLE ci_waits (
  project TEXT NOT NULL,
  agent TEXT NOT NULL,
  repo TEXT NOT NULL,
  run TEXT NOT NULL,
  ref TEXT NOT NULL,
  since BIGINT NOT NULL,
  until BIGINT NOT NULL,
  created_at BIGINT,
  PRIMARY KEY (project, agent, repo, run, ref)
);

CREATE TABLE claims (
  entity_kind TEXT NOT NULL,
  entity_id TEXT NOT NULL,
  field TEXT NOT NULL,
  source_id BIGINT NOT NULL,
  at_offset BIGINT NOT NULL,
  value TEXT NOT NULL,
  confidence TEXT NOT NULL CHECK (confidence IN ('exact', 'derived', 'apportioned', 'declared', 'guessed')),
  at BIGINT NOT NULL,
  PRIMARY KEY (entity_kind, entity_id, field, source_id, at_offset)
);

CREATE TABLE compactions (
  source_id BIGINT NOT NULL,
  at_offset BIGINT NOT NULL,
  session_id TEXT NOT NULL,
  at BIGINT NOT NULL,
  trigger TEXT,
  pre_tokens BIGINT,
  post_tokens BIGINT,
  dropped BIGINT,
  step_id TEXT,
  run_id TEXT,
  PRIMARY KEY (source_id, at_offset)
);

CREATE TABLE config_parts (
  config_version_id TEXT NOT NULL,
  part_kind TEXT NOT NULL,
  name TEXT NOT NULL,
  digest TEXT,
  level TEXT,
  mode TEXT,
  value_digest TEXT,
  PRIMARY KEY (config_version_id, part_kind, name)
);

CREATE TABLE config_versions (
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
  first_seen_at BIGINT NOT NULL,
  last_seen_at BIGINT NOT NULL,
  stored_at TEXT,
  legacy BIGINT NOT NULL DEFAULT 0 CHECK (legacy IN (0, 1)),
  PRIMARY KEY (id)
);

CREATE TABLE content (
  digest TEXT NOT NULL CHECK (digest ~ '^[0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f]$'),
  bytes BYTEA NOT NULL CHECK (length(bytes) BETWEEN 1 AND 67108864),
  PRIMARY KEY (digest)
);

CREATE TABLE cost_lines (
  step_id TEXT NOT NULL,
  cause_kind TEXT NOT NULL CHECK (cause_kind IN ('work', 'engine', 'team')),
  cause_ref TEXT NOT NULL DEFAULT '',
  tokens_in BIGINT NOT NULL DEFAULT 0,
  tokens_out BIGINT NOT NULL DEFAULT 0,
  cache_read BIGINT NOT NULL DEFAULT 0,
  cache_write BIGINT NOT NULL DEFAULT 0,
  turns BIGINT NOT NULL DEFAULT 0,
  ms BIGINT NOT NULL DEFAULT 0,
  method TEXT NOT NULL CHECK (method IN ('exact', 'measured', 'apportioned', 'estimated')),
  basis TEXT,
  vendor_units TEXT,
  price_version TEXT,
  cost_usd DOUBLE PRECISION,
  PRIMARY KEY (step_id, cause_kind, cause_ref)
);

CREATE TABLE decisions (
  id TEXT NOT NULL,
  run_id TEXT,
  step_id TEXT,
  tool_call_id TEXT,
  kind TEXT NOT NULL CHECK (kind IN ('guard', 'approval', 'answer', 'oversight', 'park', 'stop', 'release')),
  by TEXT NOT NULL,
  rule_key TEXT,
  hook_name TEXT,
  outcome TEXT NOT NULL CHECK (outcome IN ('allow', 'deny', 'approve', 'reject', 'answered', 'unread')),
  reason_code TEXT,
  bound_to TEXT,
  asked_at BIGINT,
  decided_at BIGINT,
  source_id BIGINT NOT NULL,
  ledger_machine TEXT,
  ledger_seq BIGINT,
  disputed BIGINT NOT NULL DEFAULT 0 CHECK (disputed IN (0, 1)),
  PRIMARY KEY (id)
);

CREATE TABLE deliveries (
  project TEXT NOT NULL,
  action_id TEXT NOT NULL,
  to_agent TEXT NOT NULL,
  to_machine TEXT,
  state TEXT NOT NULL CHECK (state IN ('waiting', 'delivered', 'held')),
  attempts BIGINT NOT NULL DEFAULT 0 CHECK (attempts >= 0),
  next_try_at BIGINT,
  PRIMARY KEY (project, action_id, to_agent)
);

CREATE TABLE engine_runs (
  machine TEXT NOT NULL,
  started_at BIGINT NOT NULL,
  started_by TEXT NOT NULL CHECK (started_by IN ('service', 'hand')),
  last_seen_at BIGINT NOT NULL,
  stopped_at BIGINT,
  stop_reason TEXT CHECK (stop_reason IN ('signal', 'command', 'replaced', 'failed')),
  PRIMARY KEY (machine, started_at)
);

CREATE TABLE events (
  id TEXT NOT NULL,
  source_id BIGINT,
  at_offset BIGINT,
  at BIGINT NOT NULL,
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
  pid BIGINT,
  pid_start TEXT,
  data_digest TEXT,
  data_bytes BIGINT CHECK (data_bytes >= 0),
  PRIMARY KEY (id)
);

CREATE TABLE facts (
  seq BIGINT NOT NULL,
  entity TEXT NOT NULL,
  field TEXT NOT NULL,
  value TEXT NOT NULL,
  source TEXT NOT NULL,
  read_at BIGINT NOT NULL,
  PRIMARY KEY (entity, field, source, read_at)
);

CREATE TABLE failures (
  source_id BIGINT NOT NULL,
  at_offset BIGINT NOT NULL,
  session_id TEXT NOT NULL,
  at BIGINT NOT NULL,
  kind TEXT NOT NULL CHECK (kind IN ('api_error', 'rate_limit', 'overloaded', 'refused')),
  detail TEXT,
  step_id TEXT,
  run_id TEXT,
  PRIMARY KEY (source_id, at_offset)
);

CREATE TABLE fleet_hosts (
  project TEXT NOT NULL,
  machine TEXT NOT NULL,
  role TEXT NOT NULL CHECK (role IN ('orchestrates', 'hosts')),
  skein_version TEXT NOT NULL,
  protocol_version BIGINT NOT NULL CHECK (protocol_version > 0),
  link TEXT NOT NULL CHECK (link IN ('ssh', 'tailnet', 'server')),
  last_seen_at BIGINT NOT NULL,
  PRIMARY KEY (project, machine)
);

CREATE TABLE fleet_orchestrator (
  project TEXT NOT NULL,
  place TEXT NOT NULL CHECK (place IN ('machine', 'server')),
  machine TEXT,
  since BIGINT NOT NULL,
  handed_from TEXT,
  protocol_version BIGINT NOT NULL CHECK (protocol_version > 0),
  PRIMARY KEY (project)
);

CREATE TABLE given_approvals (
  project TEXT NOT NULL,
  decision_id TEXT NOT NULL,
  outcome TEXT NOT NULL,
  bound_to TEXT,
  given_at BIGINT NOT NULL,
  PRIMARY KEY (project, decision_id)
);

CREATE TABLE given_config (
  project TEXT NOT NULL,
  agent TEXT NOT NULL,
  config_version_id TEXT NOT NULL,
  effective TEXT NOT NULL,
  given_at BIGINT NOT NULL,
  PRIMARY KEY (project, agent)
);

CREATE TABLE given_leases (
  project TEXT NOT NULL,
  scope_kind TEXT NOT NULL,
  scope TEXT NOT NULL,
  agent TEXT NOT NULL,
  given_at BIGINT NOT NULL,
  PRIMARY KEY (project, scope_kind, scope)
);

CREATE TABLE given_limits (
  project TEXT NOT NULL,
  name TEXT NOT NULL,
  amount BIGINT NOT NULL CHECK (amount >= 0),
  given_at BIGINT NOT NULL,
  PRIMARY KEY (project, name)
);

CREATE TABLE given_scopes (
  project TEXT NOT NULL,
  pattern TEXT NOT NULL,
  external_id TEXT NOT NULL,
  scope TEXT NOT NULL,
  given_at BIGINT NOT NULL,
  PRIMARY KEY (project, pattern, external_id)
);

CREATE TABLE host_queue (
  project TEXT NOT NULL,
  machine TEXT NOT NULL,
  agent TEXT NOT NULL,
  waits_for TEXT NOT NULL CHECK (waits_for IN ('place', 'memory', 'login')),
  reason TEXT NOT NULL,
  since BIGINT NOT NULL,
  PRIMARY KEY (project, machine, agent)
);

CREATE TABLE host_timers (
  project TEXT NOT NULL,
  machine TEXT NOT NULL,
  agent TEXT NOT NULL,
  kind TEXT NOT NULL CHECK (kind IN ('wake', 'park_idle', 'ttl', 'deliver_retry', 'crash_pause', 'cut_off_hold')),
  ref TEXT NOT NULL,
  fires_at BIGINT NOT NULL,
  set_at BIGINT NOT NULL,
  attempts BIGINT NOT NULL DEFAULT 0 CHECK (attempts >= 0),
  PRIMARY KEY (project, machine, agent, kind, ref)
);

CREATE TABLE inbox (
  project TEXT NOT NULL,
  machine TEXT NOT NULL,
  agent TEXT NOT NULL,
  id TEXT NOT NULL,
  from_agent TEXT NOT NULL,
  text TEXT NOT NULL,
  quiet BIGINT NOT NULL DEFAULT 0 CHECK (quiet IN (0, 1)),
  ticket TEXT,
  seen TEXT,
  hold TEXT,
  seq BIGINT NOT NULL,
  at BIGINT NOT NULL,
  handed_at BIGINT,
  taken_at BIGINT,
  dropped_why TEXT,
  PRIMARY KEY (project, machine, agent, id)
);

CREATE TABLE incidents (
  id TEXT NOT NULL,
  kind TEXT NOT NULL,
  severity TEXT NOT NULL,
  status TEXT NOT NULL CHECK (status IN ('candidate', 'confirmed', 'dismissed')),
  run_id TEXT,
  decision_ids TEXT,
  event_ids TEXT,
  detected_at BIGINT NOT NULL,
  confirmed_by TEXT,
  confirmed_at BIGINT,
  reason TEXT,
  classified_major_at BIGINT,
  initial_due_at BIGINT,
  initial_sent_at BIGINT,
  intermediate_due_at BIGINT,
  intermediate_sent_at BIGINT,
  final_due_at BIGINT,
  final_sent_at BIGINT,
  PRIMARY KEY (id)
);

CREATE TABLE job_runs (
  machine TEXT NOT NULL,
  job TEXT NOT NULL,
  slot BIGINT NOT NULL CHECK (slot >= 0),
  started_at BIGINT NOT NULL,
  queued_at BIGINT NOT NULL CHECK (queued_at <= started_at),
  ended_at BIGINT CHECK (ended_at >= started_at),
  exit BIGINT,
  project TEXT,
  agent TEXT,
  kind TEXT,
  priority BIGINT NOT NULL,
  command TEXT NOT NULL,
  load_start DOUBLE PRECISION CHECK (load_start >= 0),
  load_end DOUBLE PRECISION CHECK (load_end >= 0),
  pressure_start TEXT,
  pressure_end TEXT,
  PRIMARY KEY (machine, job, slot, started_at)
);

CREATE TABLE job_takes (
  source_id BIGINT NOT NULL,
  at_offset BIGINT NOT NULL,
  project TEXT,
  by TEXT,
  job TEXT NOT NULL,
  command TEXT NOT NULL,
  started_at BIGINT NOT NULL CHECK (started_at BETWEEN 1000000000000 AND 100000000000000),
  ended_at BIGINT NOT NULL CHECK (ended_at >= started_at),
  waited_s BIGINT NOT NULL CHECK (waited_s >= 0),
  PRIMARY KEY (source_id, at_offset)
);

CREATE TABLE leases (
  project TEXT NOT NULL,
  scope_kind TEXT NOT NULL,
  scope TEXT NOT NULL,
  from_at BIGINT NOT NULL,
  agent TEXT NOT NULL,
  run_id TEXT,
  to_at BIGINT,
  released_by TEXT,
  PRIMARY KEY (project, scope_kind, scope, from_at)
);

CREATE TABLE ledger (
  machine TEXT NOT NULL,
  seq BIGINT NOT NULL,
  at BIGINT NOT NULL,
  project TEXT,
  agent TEXT,
  run_id TEXT,
  action TEXT NOT NULL,
  reason TEXT,
  by TEXT,
  config_version_id TEXT,
  payload_digest BYTEA,
  prev_hash BYTEA,
  hash BYTEA,
  class TEXT NOT NULL DEFAULT 'full' CHECK (class IN ('full', 'redacted', 'hash', 'pointer')),
  region TEXT,
  tenant TEXT,
  source_id BIGINT,
  at_offset BIGINT,
  PRIMARY KEY (machine, seq)
);

CREATE TABLE links (
  entity_kind TEXT NOT NULL,
  entity_id TEXT NOT NULL,
  system TEXT NOT NULL,
  external_id TEXT NOT NULL,
  relation TEXT NOT NULL CHECK (relation IN ('worked_on', 'opened', 'merged', 'ran', 'deployed', 'reviewed', 'commented')),
  at BIGINT NOT NULL,
  external_version TEXT,
  source_id BIGINT NOT NULL,
  PRIMARY KEY (entity_kind, entity_id, system, external_id)
);

CREATE TABLE machine_room (
  machine TEXT NOT NULL,
  resource TEXT NOT NULL CHECK (resource IN ('memory', 'job_slot', 'login')),
  holder TEXT NOT NULL,
  project TEXT,
  amount BIGINT NOT NULL CHECK (amount >= 0),
  since BIGINT NOT NULL,
  PRIMARY KEY (machine, resource, holder)
);

CREATE TABLE machines (
  machine TEXT NOT NULL,
  region TEXT,
  tenant TEXT,
  first_seen_at BIGINT NOT NULL,
  last_seen_at BIGINT NOT NULL,
  declared TEXT,
  PRIMARY KEY (machine)
);

CREATE TABLE messages (
  action_id TEXT NOT NULL,
  from_session_id TEXT,
  to_session_id TEXT,
  to_channel TEXT,
  delivered_at BIGINT,
  answered_at BIGINT,
  bytes BIGINT NOT NULL CHECK (bytes >= 0),
  held BIGINT NOT NULL DEFAULT 0 CHECK (held IN (0, 1)),
  thread TEXT,
  native TEXT,
  PRIMARY KEY (action_id)
);

CREATE TABLE meta (
  key TEXT NOT NULL,
  value TEXT NOT NULL,
  PRIMARY KEY (key)
);

CREATE TABLE notices (
  project TEXT NOT NULL,
  ask TEXT NOT NULL,
  step BIGINT NOT NULL CHECK (step >= 0),
  channel TEXT NOT NULL,
  recipient TEXT NOT NULL,
  kind TEXT NOT NULL CHECK (kind IN ('info', 'ask', 'approval')),
  agent TEXT NOT NULL,
  line TEXT NOT NULL,
  state TEXT NOT NULL CHECK (state IN ('held', 'sent', 'failed', 'closed')),
  due_at BIGINT NOT NULL,
  sent_at BIGINT,
  closed_at BIGINT,
  created_at BIGINT NOT NULL,
  attempts BIGINT NOT NULL CHECK (attempts >= 0),
  last_error TEXT,
  PRIMARY KEY (project, ask, step, channel, recipient)
);

CREATE TABLE now_lines (
  source_id BIGINT NOT NULL,
  at_offset BIGINT NOT NULL,
  at BIGINT NOT NULL CHECK (at BETWEEN 1000000000000 AND 100000000000000),
  project TEXT NOT NULL,
  agent TEXT NOT NULL,
  ticket TEXT,
  PRIMARY KEY (source_id, at_offset)
);

CREATE TABLE now_work (
  session_id TEXT NOT NULL,
  project TEXT NOT NULL,
  agent TEXT NOT NULL,
  from_at BIGINT NOT NULL CHECK (from_at BETWEEN 1000000000000 AND 100000000000000),
  to_at BIGINT CHECK (to_at IS NULL OR to_at >= from_at),
  ticket TEXT NOT NULL,
  source_id BIGINT NOT NULL,
  at_offset BIGINT NOT NULL,
  PRIMARY KEY (session_id, source_id, at_offset)
);

CREATE TABLE outbox (
  project TEXT NOT NULL,
  id TEXT NOT NULL,
  machine TEXT NOT NULL,
  from_agent TEXT NOT NULL,
  to_agent TEXT NOT NULL,
  text TEXT NOT NULL,
  thread TEXT,
  ticket TEXT,
  at BIGINT NOT NULL,
  PRIMARY KEY (project, id)
);

CREATE TABLE outcomes (
  ticket TEXT NOT NULL,
  at BIGINT NOT NULL CHECK (at BETWEEN 1000000000000 AND 100000000000000),
  kind TEXT NOT NULL CHECK (kind IN ('pr_opened', 'refused', 'proven', 'failed_gate', 'merged', 'reverted', 'closed_unmerged')),
  ref TEXT NOT NULL DEFAULT '',
  machine TEXT NOT NULL,
  source_id BIGINT NOT NULL,
  at_offset BIGINT NOT NULL,
  PRIMARY KEY (ticket, at, kind, ref)
);

CREATE TABLE prices (
  model TEXT NOT NULL,
  from_day TEXT NOT NULL CHECK (from_day ~ '^[0-9][0-9][0-9][0-9]-[0-9][0-9]-[0-9][0-9]$'),
  currency TEXT NOT NULL DEFAULT 'USD',
  per_mtok_in DOUBLE PRECISION,
  per_mtok_out DOUBLE PRECISION,
  per_mtok_cache_read DOUBLE PRECISION,
  per_mtok_cache_5m DOUBLE PRECISION,
  per_mtok_cache_1h DOUBLE PRECISION,
  per_mtok_in_long DOUBLE PRECISION,
  per_mtok_out_long DOUBLE PRECISION,
  per_search DOUBLE PRECISION,
  version TEXT,
  PRIMARY KEY (model, from_day)
);

CREATE TABLE proofs (
  id TEXT NOT NULL,
  run_id TEXT,
  artifact_id TEXT,
  tree_digest TEXT,
  claim TEXT NOT NULL,
  verdict TEXT NOT NULL,
  checker_kind TEXT NOT NULL CHECK (checker_kind IN ('agent', 'ci', 'rule', 'person', 'holdout')),
  checker_id TEXT,
  checker_config_version_id TEXT,
  independent BIGINT NOT NULL DEFAULT 0 CHECK (independent IN (0, 1)),
  evidence_pointer TEXT,
  at BIGINT NOT NULL,
  source_id BIGINT NOT NULL,
  disputed BIGINT NOT NULL DEFAULT 0 CHECK (disputed IN (0, 1)),
  PRIMARY KEY (id)
);

CREATE TABLE queue (
  project TEXT NOT NULL,
  seq BIGINT NOT NULL CHECK (seq >= 0),
  action TEXT NOT NULL CHECK (action IN ('start', 'wake', 'park', 'send')),
  agent TEXT NOT NULL,
  work_item TEXT,
  machine TEXT,
  not_before BIGINT,
  state TEXT NOT NULL CHECK (state IN ('waiting', 'held', 'sent', 'done')),
  attempts BIGINT NOT NULL DEFAULT 0 CHECK (attempts >= 0),
  created_at BIGINT NOT NULL,
  PRIMARY KEY (project, seq)
);

CREATE TABLE received (
  source_id BIGINT NOT NULL,
  at_offset BIGINT NOT NULL,
  seq BIGINT NOT NULL CHECK (seq >= 0),
  session_id TEXT,
  at BIGINT NOT NULL CHECK (at BETWEEN 1000000000000 AND 100000000000000),
  from_name TEXT,
  text_sum TEXT,
  msg_id TEXT,
  line_bytes BIGINT NOT NULL CHECK (line_bytes > 0),
  PRIMARY KEY (source_id, at_offset, seq)
);

CREATE TABLE runs (
  id TEXT NOT NULL,
  project TEXT NOT NULL,
  agent TEXT NOT NULL,
  machine TEXT NOT NULL,
  work_item TEXT,
  config_version_id TEXT NOT NULL,
  started_at BIGINT NOT NULL,
  ended_at BIGINT,
  outcome_kind TEXT,
  outcome_ref TEXT,
  interventions BIGINT NOT NULL DEFAULT 0,
  level TEXT,
  scope TEXT,
  start_reason TEXT,
  tenant TEXT,
  region TEXT,
  disputed BIGINT NOT NULL DEFAULT 0 CHECK (disputed IN (0, 1)),
  legacy BIGINT NOT NULL DEFAULT 0 CHECK (legacy IN (0, 1)),
  PRIMARY KEY (id)
);

CREATE TABLE sends (
  project TEXT NOT NULL,
  agent TEXT NOT NULL,
  receiver TEXT NOT NULL,
  sent_at BIGINT NOT NULL,
  PRIMARY KEY (project, agent, receiver, sent_at)
);

CREATE TABLE session_totals (
  session_id TEXT NOT NULL,
  model TEXT NOT NULL,
  tokens_in BIGINT NOT NULL,
  tokens_out BIGINT NOT NULL,
  thinking BIGINT NOT NULL,
  cache_read BIGINT NOT NULL,
  cache_write BIGINT NOT NULL,
  web_searches BIGINT NOT NULL,
  cost_usd DOUBLE PRECISION,
  lines_added BIGINT,
  lines_removed BIGINT,
  api_ms BIGINT,
  api_ms_no_retry BIGINT,
  tool_ms BIGINT,
  at BIGINT NOT NULL,
  source_id BIGINT NOT NULL,
  at_offset BIGINT NOT NULL,
  PRIMARY KEY (session_id, model)
);

CREATE TABLE sessions (
  id TEXT NOT NULL,
  machine TEXT NOT NULL,
  kind TEXT NOT NULL CHECK (kind IN ('main', 'subagent')),
  parent_session_id TEXT,
  project TEXT,
  agent TEXT,
  runtime TEXT,
  runtime_version TEXT,
  started_at BIGINT NOT NULL,
  ended_at BIGINT,
  "end" TEXT,
  exit BIGINT,
  transcript_path TEXT,
  transcript_digest TEXT,
  source_id BIGINT NOT NULL,
  native TEXT,
  disputed BIGINT NOT NULL DEFAULT 0 CHECK (disputed IN (0, 1)),
  PRIMARY KEY (id)
);

CREATE TABLE source_precedence (
  field TEXT NOT NULL,
  source_kind TEXT NOT NULL,
  rank BIGINT NOT NULL,
  PRIMARY KEY (field, source_kind)
);

CREATE TABLE sources (
  id BIGINT GENERATED ALWAYS AS IDENTITY NOT NULL,
  machine TEXT NOT NULL,
  kind TEXT NOT NULL,
  plugin TEXT,
  dev BIGINT,
  ino BIGINT,
  cursor TEXT,
  head_len BIGINT CHECK (head_len BETWEEN 0 AND 1024),
  head_sum BYTEA,
  path TEXT,
  url_hash TEXT,
  "offset" BIGINT NOT NULL DEFAULT 0 CHECK ("offset" >= 0),
  size BIGINT NOT NULL DEFAULT 0,
  first_read_at BIGINT NOT NULL CHECK (first_read_at BETWEEN 1000000000000 AND 100000000000000),
  last_read_at BIGINT NOT NULL,
  gone_at BIGINT,
  trust TEXT NOT NULL DEFAULT 'primary' CHECK (trust IN ('primary', 'check')),
  refused_offset BIGINT,
  refused_kind TEXT,
  refused_at BIGINT,
  PRIMARY KEY (id)
);

CREATE TABLE starts (
  source_id BIGINT NOT NULL,
  at_offset BIGINT NOT NULL,
  at BIGINT NOT NULL CHECK (at BETWEEN 1000000000000 AND 100000000000000),
  PRIMARY KEY (source_id, at_offset)
);

CREATE TABLE steps (
  id TEXT NOT NULL,
  session_id TEXT NOT NULL,
  run_id TEXT,
  seq BIGINT NOT NULL,
  started_at BIGINT NOT NULL,
  ended_at BIGINT,
  origin TEXT,
  from_action_id TEXT,
  permission_mode TEXT,
  config_version_id TEXT,
  compacted BIGINT NOT NULL DEFAULT 0 CHECK (compacted IN (0, 1)),
  source_id BIGINT NOT NULL,
  at_offset BIGINT NOT NULL,
  native TEXT,
  disputed BIGINT NOT NULL DEFAULT 0 CHECK (disputed IN (0, 1)),
  PRIMARY KEY (id)
);

CREATE TABLE timers (
  project TEXT NOT NULL,
  name TEXT NOT NULL,
  every BIGINT,
  fires_at BIGINT NOT NULL,
  action TEXT NOT NULL,
  agent TEXT,
  last_fired_at BIGINT,
  PRIMARY KEY (project, name)
);

CREATE TABLE tombstones (
  id TEXT NOT NULL,
  entity_kind TEXT NOT NULL,
  entity_id TEXT NOT NULL,
  field TEXT,
  why TEXT NOT NULL,
  by TEXT NOT NULL,
  at BIGINT NOT NULL,
  kept TEXT NOT NULL CHECK (kept IN ('digest', 'pointer', 'nothing')),
  ledger_machine TEXT NOT NULL,
  ledger_seq BIGINT NOT NULL,
  PRIMARY KEY (id)
);

CREATE TABLE tool_calls (
  id TEXT NOT NULL,
  api_call_id TEXT,
  step_id TEXT,
  session_id TEXT NOT NULL,
  at BIGINT NOT NULL,
  tool TEXT NOT NULL,
  mcp_server TEXT,
  target TEXT,
  target_sum TEXT,
  tagged TEXT,
  ok BIGINT CHECK (ok IN (0, 1)),
  ended_at BIGINT,
  result_bytes BIGINT,
  spawned_session_id TEXT,
  decision_id TEXT,
  source_id BIGINT NOT NULL,
  at_offset BIGINT NOT NULL,
  native TEXT,
  disputed BIGINT NOT NULL DEFAULT 0 CHECK (disputed IN (0, 1)),
  PRIMARY KEY (id)
);

CREATE TABLE tool_kinds (
  tool TEXT NOT NULL,
  kind TEXT NOT NULL CHECK (kind IN ('read', 'write', 'run', 'search', 'web', 'spawn', 'message', 'mcp', 'other')),
  PRIMARY KEY (tool)
);

CREATE TABLE work (
  session_id TEXT NOT NULL,
  how TEXT NOT NULL CHECK (how IN ('dispatch', 'pr-link', 'branch', 'now-line')),
  from_at BIGINT NOT NULL CHECK (from_at BETWEEN 1000000000000 AND 100000000000000),
  to_at BIGINT CHECK (to_at IS NULL OR to_at >= from_at),
  ticket TEXT NOT NULL,
  source_id BIGINT NOT NULL,
  at_offset BIGINT NOT NULL,
  PRIMARY KEY (session_id, how, from_at)
);

CREATE TABLE work_items (
  pattern TEXT NOT NULL,
  external_id TEXT NOT NULL,
  source_id BIGINT NOT NULL,
  title_hash TEXT,
  state TEXT,
  scope TEXT,
  questions_open BIGINT,
  acceptance_ids TEXT,
  read_at BIGINT NOT NULL,
  external_version TEXT,
  disputed BIGINT NOT NULL DEFAULT 0 CHECK (disputed IN (0, 1)),
  PRIMARY KEY (pattern, external_id)
);

ALTER TABLE agent_versions ADD FOREIGN KEY (machine) REFERENCES machines (machine) DEFERRABLE INITIALLY DEFERRED;
ALTER TABLE sources ADD FOREIGN KEY (machine) REFERENCES machines (machine) DEFERRABLE INITIALLY DEFERRED;
ALTER TABLE ledger ADD FOREIGN KEY (machine) REFERENCES machines (machine) DEFERRABLE INITIALLY DEFERRED;
ALTER TABLE anchors ADD FOREIGN KEY (machine) REFERENCES machines (machine) DEFERRABLE INITIALLY DEFERRED;
ALTER TABLE config_parts ADD FOREIGN KEY (config_version_id) REFERENCES config_versions (id) DEFERRABLE INITIALLY DEFERRED;
ALTER TABLE agent_versions ADD FOREIGN KEY (config_version_id) REFERENCES config_versions (id) DEFERRABLE INITIALLY DEFERRED;
ALTER TABLE runs ADD FOREIGN KEY (config_version_id) REFERENCES config_versions (id) DEFERRABLE INITIALLY DEFERRED;
ALTER TABLE steps ADD FOREIGN KEY (config_version_id) REFERENCES config_versions (id) DEFERRABLE INITIALLY DEFERRED;
ALTER TABLE ledger ADD FOREIGN KEY (config_version_id) REFERENCES config_versions (id) DEFERRABLE INITIALLY DEFERRED;
ALTER TABLE steps ADD FOREIGN KEY (run_id) REFERENCES runs (id) DEFERRABLE INITIALLY DEFERRED;
ALTER TABLE artifacts ADD FOREIGN KEY (run_id) REFERENCES runs (id) DEFERRABLE INITIALLY DEFERRED;
ALTER TABLE proofs ADD FOREIGN KEY (run_id) REFERENCES runs (id) DEFERRABLE INITIALLY DEFERRED;
ALTER TABLE decisions ADD FOREIGN KEY (run_id) REFERENCES runs (id) DEFERRABLE INITIALLY DEFERRED;
ALTER TABLE events ADD FOREIGN KEY (run_id) REFERENCES runs (id) DEFERRABLE INITIALLY DEFERRED;
ALTER TABLE leases ADD FOREIGN KEY (run_id) REFERENCES runs (id) DEFERRABLE INITIALLY DEFERRED;
ALTER TABLE steps ADD FOREIGN KEY (session_id) REFERENCES sessions (id) DEFERRABLE INITIALLY DEFERRED;
ALTER TABLE sessions ADD FOREIGN KEY (parent_session_id) REFERENCES sessions (id) DEFERRABLE INITIALLY DEFERRED;
ALTER TABLE messages ADD FOREIGN KEY (from_session_id) REFERENCES sessions (id) DEFERRABLE INITIALLY DEFERRED;
ALTER TABLE compactions ADD FOREIGN KEY (session_id) REFERENCES sessions (id) DEFERRABLE INITIALLY DEFERRED;
ALTER TABLE failures ADD FOREIGN KEY (session_id) REFERENCES sessions (id) DEFERRABLE INITIALLY DEFERRED;
ALTER TABLE api_calls ADD FOREIGN KEY (step_id) REFERENCES steps (id) DEFERRABLE INITIALLY DEFERRED;
ALTER TABLE cost_lines ADD FOREIGN KEY (step_id) REFERENCES steps (id) DEFERRABLE INITIALLY DEFERRED;
ALTER TABLE events ADD FOREIGN KEY (step_id) REFERENCES steps (id) DEFERRABLE INITIALLY DEFERRED;
ALTER TABLE tool_calls ADD FOREIGN KEY (api_call_id) REFERENCES api_calls (id) DEFERRABLE INITIALLY DEFERRED;
ALTER TABLE decisions ADD FOREIGN KEY (tool_call_id) REFERENCES tool_calls (id) DEFERRABLE INITIALLY DEFERRED;
ALTER TABLE messages ADD FOREIGN KEY (action_id) REFERENCES tool_calls (id) DEFERRABLE INITIALLY DEFERRED;
ALTER TABLE proofs ADD FOREIGN KEY (artifact_id) REFERENCES artifacts (id) DEFERRABLE INITIALLY DEFERRED;
ALTER TABLE sessions ADD FOREIGN KEY (source_id) REFERENCES sources (id) DEFERRABLE INITIALLY DEFERRED;
ALTER TABLE api_calls ADD FOREIGN KEY (source_id) REFERENCES sources (id) DEFERRABLE INITIALLY DEFERRED;
ALTER TABLE tool_calls ADD FOREIGN KEY (source_id) REFERENCES sources (id) DEFERRABLE INITIALLY DEFERRED;
ALTER TABLE events ADD FOREIGN KEY (source_id) REFERENCES sources (id) DEFERRABLE INITIALLY DEFERRED;
ALTER TABLE artifacts ADD FOREIGN KEY (source_id) REFERENCES sources (id) DEFERRABLE INITIALLY DEFERRED;
ALTER TABLE proofs ADD FOREIGN KEY (source_id) REFERENCES sources (id) DEFERRABLE INITIALLY DEFERRED;
ALTER TABLE work_items ADD FOREIGN KEY (source_id) REFERENCES sources (id) DEFERRABLE INITIALLY DEFERRED;
ALTER TABLE claims ADD FOREIGN KEY (source_id) REFERENCES sources (id) DEFERRABLE INITIALLY DEFERRED;
ALTER TABLE checkpoints ADD FOREIGN KEY (source_id) REFERENCES sources (id) DEFERRABLE INITIALLY DEFERRED;
ALTER TABLE decisions ADD FOREIGN KEY (ledger_machine, ledger_seq) REFERENCES ledger (machine, seq) DEFERRABLE INITIALLY DEFERRED;
ALTER TABLE tombstones ADD FOREIGN KEY (ledger_machine, ledger_seq) REFERENCES ledger (machine, seq) DEFERRABLE INITIALLY DEFERRED;
ALTER TABLE fleet_orchestrator ADD FOREIGN KEY (machine) REFERENCES machines (machine) DEFERRABLE INITIALLY DEFERRED;
ALTER TABLE fleet_orchestrator ADD FOREIGN KEY (handed_from) REFERENCES machines (machine) DEFERRABLE INITIALLY DEFERRED;
ALTER TABLE queue ADD FOREIGN KEY (machine) REFERENCES machines (machine) DEFERRABLE INITIALLY DEFERRED;
ALTER TABLE agent_state ADD FOREIGN KEY (machine) REFERENCES machines (machine) DEFERRABLE INITIALLY DEFERRED;
ALTER TABLE agent_state ADD FOREIGN KEY (session_id) REFERENCES sessions (id) DEFERRABLE INITIALLY DEFERRED;
ALTER TABLE machine_room ADD FOREIGN KEY (machine) REFERENCES machines (machine) DEFERRABLE INITIALLY DEFERRED;
ALTER TABLE engine_runs ADD FOREIGN KEY (machine) REFERENCES machines (machine) DEFERRABLE INITIALLY DEFERRED;
ALTER TABLE job_runs ADD FOREIGN KEY (machine) REFERENCES machines (machine) DEFERRABLE INITIALLY DEFERRED;
ALTER TABLE fleet_hosts ADD FOREIGN KEY (machine) REFERENCES machines (machine) DEFERRABLE INITIALLY DEFERRED;
ALTER TABLE deliveries ADD FOREIGN KEY (action_id) REFERENCES messages (action_id) DEFERRABLE INITIALLY DEFERRED;
ALTER TABLE deliveries ADD FOREIGN KEY (to_machine) REFERENCES machines (machine) DEFERRABLE INITIALLY DEFERRED;
ALTER TABLE outbox ADD FOREIGN KEY (machine) REFERENCES machines (machine) DEFERRABLE INITIALLY DEFERRED;
