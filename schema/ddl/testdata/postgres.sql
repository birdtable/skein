CREATE TABLE IF NOT EXISTS account_windows (
  machine TEXT NOT NULL,
  account TEXT NOT NULL,
  limit_window TEXT NOT NULL,
  used_pct DOUBLE PRECISION,
  resets_at BIGINT,
  since BIGINT NOT NULL,
  read_since BIGINT,
  unread TEXT,
  PRIMARY KEY (machine, account, limit_window)
);
CREATE TABLE IF NOT EXISTS agent_configs (
  project TEXT NOT NULL,
  agent TEXT NOT NULL,
  kind TEXT NOT NULL CHECK (kind IN ('effective', 'version')),
  key TEXT NOT NULL,
  body TEXT NOT NULL,
  at BIGINT NOT NULL,
  PRIMARY KEY (project, agent, kind, key)
);
CREATE TABLE IF NOT EXISTS agent_shown (
  project TEXT NOT NULL,
  agent TEXT NOT NULL,
  state TEXT,
  state_why TEXT,
  state_note TEXT,
  state_asks TEXT,
  state_source TEXT,
  state_since BIGINT,
  state_at BIGINT,
  context_used BIGINT CHECK (context_used >= 0),
  context_limit BIGINT CHECK (context_limit > 0),
  context_why TEXT,
  context_at BIGINT,
  dirty BIGINT CHECK (dirty >= 0),
  unpushed BIGINT CHECK (unpushed >= 0),
  work_why TEXT,
  work_at BIGINT,
  need TEXT,
  need_why TEXT,
  need_at BIGINT,
  pane TEXT,
  pane_exit BIGINT,
  pane_why TEXT,
  pane_started BIGINT,
  pane_at BIGINT,
  PRIMARY KEY (project, agent)
);
CREATE TABLE IF NOT EXISTS agent_state (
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
CREATE TABLE IF NOT EXISTS agent_versions (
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
CREATE TABLE IF NOT EXISTS anchors (
  machine TEXT NOT NULL,
  anchored_at BIGINT NOT NULL,
  seq BIGINT NOT NULL,
  hash BYTEA NOT NULL,
  anchor_kind TEXT NOT NULL,
  receipt_pointer TEXT,
  reason TEXT CHECK ((reason IS NULL) = (receipt_pointer IS NOT NULL)),
  PRIMARY KEY (machine, anchored_at)
);
CREATE TABLE IF NOT EXISTS api_calls (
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
CREATE TABLE IF NOT EXISTS app_looks (
  project TEXT NOT NULL,
  looked_at BIGINT NOT NULL,
  PRIMARY KEY (project)
);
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
  at BIGINT NOT NULL,
  class TEXT NOT NULL DEFAULT 'full' CHECK (class IN ('full', 'redacted', 'hash', 'pointer')),
  source_id BIGINT NOT NULL,
  at_offset BIGINT NOT NULL,
  native TEXT,
  disputed BIGINT NOT NULL DEFAULT 0 CHECK (disputed IN (0, 1)),
  PRIMARY KEY (id)
);
CREATE TABLE IF NOT EXISTS backgrounds (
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
CREATE TABLE IF NOT EXISTS bindings (
  project TEXT NOT NULL,
  agent TEXT NOT NULL,
  session_id TEXT NOT NULL,
  transcript TEXT,
  cwd TEXT,
  pid BIGINT,
  pid_start TEXT,
  source TEXT,
  config TEXT,
  home TEXT,
  account TEXT,
  account_by TEXT CHECK (account_by IN ('command', 'roster')),
  run_id TEXT,
  at BIGINT NOT NULL,
  step BIGINT NOT NULL DEFAULT 0 CHECK (step >= 0),
  in_turn BIGINT NOT NULL DEFAULT 0 CHECK (in_turn IN (0, 1)),
  PRIMARY KEY (project, agent)
);
CREATE TABLE IF NOT EXISTS checkpoints (
  source_id BIGINT NOT NULL,
  format BIGINT NOT NULL,
  state BYTEA NOT NULL CHECK (length(state) <= 262144),
  state_sum BYTEA NOT NULL,
  PRIMARY KEY (source_id)
);
CREATE TABLE IF NOT EXISTS ci_waits (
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
CREATE TABLE IF NOT EXISTS claims (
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
CREATE TABLE IF NOT EXISTS compactions (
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
CREATE TABLE IF NOT EXISTS config_parts (
  config_version_id TEXT NOT NULL,
  part_kind TEXT NOT NULL,
  name TEXT NOT NULL,
  digest TEXT,
  level TEXT,
  mode TEXT,
  value_digest TEXT,
  PRIMARY KEY (config_version_id, part_kind, name)
);
CREATE TABLE IF NOT EXISTS config_starts (
  project TEXT NOT NULL,
  agent TEXT NOT NULL,
  key TEXT NOT NULL,
  flags TEXT,
  at BIGINT NOT NULL,
  PRIMARY KEY (project, agent)
);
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
  first_seen_at BIGINT NOT NULL,
  last_seen_at BIGINT NOT NULL,
  stored_at TEXT,
  PRIMARY KEY (id)
);
CREATE TABLE IF NOT EXISTS content (
  digest TEXT NOT NULL CHECK (digest ~ '^[0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f]$'),
  bytes BYTEA NOT NULL CHECK (length(bytes) BETWEEN 1 AND 67108864),
  PRIMARY KEY (digest)
);
CREATE TABLE IF NOT EXISTS cost_lines (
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
CREATE TABLE IF NOT EXISTS database_sizes (
  machine TEXT NOT NULL,
  database TEXT NOT NULL,
  day BIGINT NOT NULL,
  measured_at BIGINT NOT NULL,
  bytes BIGINT CHECK (bytes >= 0),
  unread TEXT CHECK ((bytes IS NULL) <> (unread IS NULL)),
  PRIMARY KEY (machine, database, day)
);
CREATE TABLE IF NOT EXISTS decisions (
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
  digest TEXT,
  opinion TEXT,
  PRIMARY KEY (id)
);
CREATE TABLE IF NOT EXISTS deliveries (
  project TEXT NOT NULL,
  action_id TEXT NOT NULL,
  to_agent TEXT NOT NULL,
  to_machine TEXT,
  state TEXT NOT NULL CHECK (state IN ('waiting', 'delivered', 'held')),
  attempts BIGINT NOT NULL DEFAULT 0 CHECK (attempts >= 0),
  next_try_at BIGINT,
  PRIMARY KEY (project, action_id, to_agent)
);
CREATE TABLE IF NOT EXISTS engine_fleets (
  name TEXT NOT NULL,
  roster TEXT NOT NULL CHECK (roster LIKE '/%' OR roster LIKE '_:%'),
  env TEXT NOT NULL,
  handed_at BIGINT NOT NULL,
  PRIMARY KEY (name)
);
CREATE TABLE IF NOT EXISTS engine_runs (
  machine TEXT NOT NULL,
  started_at BIGINT NOT NULL,
  started_by TEXT NOT NULL CHECK (started_by IN ('service', 'hand')),
  last_seen_at BIGINT NOT NULL,
  stopped_at BIGINT,
  stop_reason TEXT CHECK (stop_reason IN ('signal', 'command', 'replaced', 'failed')),
  rested BIGINT NOT NULL DEFAULT 0 CHECK (rested IN (0, 1)),
  PRIMARY KEY (machine, started_at)
);
CREATE TABLE IF NOT EXISTS events (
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
CREATE TABLE IF NOT EXISTS facts (
  seq BIGINT NOT NULL,
  entity TEXT NOT NULL,
  field TEXT NOT NULL,
  value TEXT NOT NULL,
  source TEXT NOT NULL,
  read_at BIGINT NOT NULL,
  PRIMARY KEY (entity, field, source, read_at)
);
CREATE TABLE IF NOT EXISTS failures (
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
CREATE TABLE IF NOT EXISTS fleet_hosts (
  project TEXT NOT NULL,
  machine TEXT NOT NULL,
  role TEXT NOT NULL CHECK (role IN ('orchestrates', 'hosts')),
  skein_version TEXT NOT NULL,
  protocol_version BIGINT NOT NULL CHECK (protocol_version > 0),
  link TEXT NOT NULL CHECK (link IN ('ssh', 'tailnet', 'server')),
  last_seen_at BIGINT NOT NULL,
  PRIMARY KEY (project, machine)
);
CREATE TABLE IF NOT EXISTS fleet_orchestrator (
  project TEXT NOT NULL,
  place TEXT NOT NULL CHECK (place IN ('machine', 'server')),
  machine TEXT,
  since BIGINT NOT NULL,
  handed_from TEXT,
  protocol_version BIGINT NOT NULL CHECK (protocol_version > 0),
  PRIMARY KEY (project)
);
CREATE TABLE IF NOT EXISTS given_approvals (
  project TEXT NOT NULL,
  decision_id TEXT NOT NULL,
  outcome TEXT NOT NULL,
  bound_to TEXT,
  given_at BIGINT NOT NULL,
  PRIMARY KEY (project, decision_id)
);
CREATE TABLE IF NOT EXISTS given_config (
  project TEXT NOT NULL,
  agent TEXT NOT NULL,
  config_version_id TEXT NOT NULL,
  effective TEXT NOT NULL,
  given_at BIGINT NOT NULL,
  PRIMARY KEY (project, agent)
);
CREATE TABLE IF NOT EXISTS given_leases (
  project TEXT NOT NULL,
  scope_kind TEXT NOT NULL,
  scope TEXT NOT NULL,
  agent TEXT NOT NULL,
  given_at BIGINT NOT NULL,
  PRIMARY KEY (project, scope_kind, scope)
);
CREATE TABLE IF NOT EXISTS given_limits (
  project TEXT NOT NULL,
  name TEXT NOT NULL,
  amount BIGINT NOT NULL CHECK (amount >= 0),
  given_at BIGINT NOT NULL,
  PRIMARY KEY (project, name)
);
CREATE TABLE IF NOT EXISTS given_scopes (
  project TEXT NOT NULL,
  pattern TEXT NOT NULL,
  external_id TEXT NOT NULL,
  scope TEXT NOT NULL,
  given_at BIGINT NOT NULL,
  PRIMARY KEY (project, pattern, external_id)
);
CREATE TABLE IF NOT EXISTS holds (
  project TEXT NOT NULL,
  agent TEXT NOT NULL,
  held_by TEXT NOT NULL,
  at BIGINT NOT NULL,
  reason TEXT CHECK (reason IN ('asleep', 'parked')),
  made_for TEXT,
  PRIMARY KEY (project, agent)
);
CREATE TABLE IF NOT EXISTS host_queue (
  project TEXT NOT NULL,
  machine TEXT NOT NULL,
  agent TEXT NOT NULL,
  waits_for TEXT NOT NULL CHECK (waits_for IN ('place', 'memory', 'login')),
  reason TEXT NOT NULL,
  since BIGINT NOT NULL,
  PRIMARY KEY (project, machine, agent)
);
CREATE TABLE IF NOT EXISTS host_timers (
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
CREATE TABLE IF NOT EXISTS inbox (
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
CREATE TABLE IF NOT EXISTS incidents (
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
CREATE TABLE IF NOT EXISTS instances (
  project TEXT NOT NULL,
  name TEXT NOT NULL,
  kind TEXT NOT NULL,
  parent TEXT NOT NULL,
  team TEXT,
  task TEXT,
  at BIGINT NOT NULL,
  PRIMARY KEY (project, name)
);
CREATE TABLE IF NOT EXISTS job_runs (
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
  cpu_s DOUBLE PRECISION CHECK (cpu_s >= 0),
  rss_peak BIGINT CHECK (rss_peak >= 0),
  load_max DOUBLE PRECISION CHECK (load_max >= 0),
  load_mean DOUBLE PRECISION CHECK (load_mean >= 0),
  load_suspect BIGINT NOT NULL DEFAULT 0 CHECK (load_suspect IN (0, 1)),
  tree TEXT,
  proves TEXT,
  PRIMARY KEY (machine, job, slot, started_at)
);
CREATE TABLE IF NOT EXISTS job_takes (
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
CREATE TABLE IF NOT EXISTS launches (
  project TEXT NOT NULL,
  agent TEXT NOT NULL,
  session_id TEXT NOT NULL,
  at BIGINT NOT NULL,
  PRIMARY KEY (project, agent)
);
CREATE TABLE IF NOT EXISTS leases (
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
CREATE TABLE IF NOT EXISTS ledger (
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
CREATE TABLE IF NOT EXISTS links (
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
CREATE TABLE IF NOT EXISTS machine_room (
  machine TEXT NOT NULL,
  resource TEXT NOT NULL CHECK (resource IN ('memory', 'job_slot', 'login')),
  holder TEXT NOT NULL,
  project TEXT,
  amount BIGINT NOT NULL CHECK (amount >= 0),
  since BIGINT NOT NULL,
  queue TEXT,
  slot BIGINT,
  job TEXT,
  agent TEXT,
  kind TEXT,
  priority BIGINT,
  pid BIGINT,
  command TEXT,
  read_since BIGINT,
  unread TEXT,
  PRIMARY KEY (machine, resource, holder)
);
CREATE TABLE IF NOT EXISTS machines (
  machine TEXT NOT NULL,
  region TEXT,
  tenant TEXT,
  first_seen_at BIGINT NOT NULL,
  last_seen_at BIGINT NOT NULL,
  declared TEXT,
  PRIMARY KEY (machine)
);
CREATE TABLE IF NOT EXISTS messages (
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
CREATE TABLE IF NOT EXISTS meta (
  key TEXT NOT NULL,
  value TEXT NOT NULL,
  PRIMARY KEY (key)
);
CREATE TABLE IF NOT EXISTS notices (
  project TEXT NOT NULL,
  ask TEXT NOT NULL,
  step BIGINT NOT NULL CHECK (step >= 0),
  channel TEXT NOT NULL,
  recipient TEXT NOT NULL,
  kind TEXT NOT NULL CHECK (kind IN ('info', 'ask', 'approval')),
  agent TEXT NOT NULL,
  line TEXT NOT NULL,
  state TEXT NOT NULL CHECK (state IN ('held', 'sent', 'failed', 'cut', 'closed')),
  due_at BIGINT NOT NULL,
  sent_at BIGINT,
  closed_at BIGINT,
  created_at BIGINT NOT NULL,
  attempts BIGINT NOT NULL CHECK (attempts >= 0),
  last_error TEXT,
  tried_at BIGINT,
  failing_since BIGINT,
  PRIMARY KEY (project, ask, step, channel, recipient)
);
CREATE TABLE IF NOT EXISTS now_lines (
  source_id BIGINT NOT NULL,
  at_offset BIGINT NOT NULL,
  at BIGINT NOT NULL CHECK (at BETWEEN 1000000000000 AND 100000000000000),
  project TEXT NOT NULL,
  agent TEXT NOT NULL,
  ticket TEXT,
  PRIMARY KEY (source_id, at_offset)
);
CREATE TABLE IF NOT EXISTS now_work (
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
CREATE TABLE IF NOT EXISTS outbox (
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
CREATE TABLE IF NOT EXISTS outcomes (
  ticket TEXT NOT NULL,
  at BIGINT NOT NULL CHECK (at BETWEEN 1000000000000 AND 100000000000000),
  kind TEXT NOT NULL CHECK (kind IN ('pr_opened', 'refused', 'proven', 'failed_gate', 'merged', 'reverted', 'closed_unmerged')),
  ref TEXT NOT NULL DEFAULT '',
  machine TEXT NOT NULL,
  source_id BIGINT NOT NULL,
  at_offset BIGINT NOT NULL,
  PRIMARY KEY (ticket, at, kind, ref)
);
CREATE TABLE IF NOT EXISTS prices (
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
CREATE TABLE IF NOT EXISTS probe_runs (
  project TEXT NOT NULL,
  name TEXT NOT NULL,
  last_run_at BIGINT NOT NULL,
  failing_since BIGINT,
  code BIGINT NOT NULL,
  output TEXT NOT NULL,
  unread BIGINT NOT NULL CHECK (unread >= 0),
  why TEXT NOT NULL,
  PRIMARY KEY (project, name)
);
CREATE TABLE IF NOT EXISTS projects (
  name TEXT NOT NULL,
  roster TEXT NOT NULL CHECK (roster LIKE '/%' OR roster LIKE '_:%'),
  registered_at BIGINT NOT NULL,
  PRIMARY KEY (name)
);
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
  independent BIGINT NOT NULL DEFAULT 0 CHECK (independent IN (0, 1)),
  evidence_pointer TEXT,
  at BIGINT NOT NULL,
  source_id BIGINT NOT NULL,
  disputed BIGINT NOT NULL DEFAULT 0 CHECK (disputed IN (0, 1)),
  PRIMARY KEY (id)
);
CREATE TABLE IF NOT EXISTS queue (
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
CREATE TABLE IF NOT EXISTS received (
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
CREATE TABLE IF NOT EXISTS runs (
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
  PRIMARY KEY (id)
);
CREATE TABLE IF NOT EXISTS sends (
  project TEXT NOT NULL,
  agent TEXT NOT NULL,
  receiver TEXT NOT NULL,
  sent_at BIGINT NOT NULL,
  PRIMARY KEY (project, agent, receiver, sent_at)
);
CREATE TABLE IF NOT EXISTS session_totals (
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
CREATE TABLE IF NOT EXISTS sessions (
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
CREATE TABLE IF NOT EXISTS source_precedence (
  field TEXT NOT NULL,
  source_kind TEXT NOT NULL,
  rank BIGINT NOT NULL,
  PRIMARY KEY (field, source_kind)
);
CREATE TABLE IF NOT EXISTS sources (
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
CREATE TABLE IF NOT EXISTS starts (
  source_id BIGINT NOT NULL,
  at_offset BIGINT NOT NULL,
  at BIGINT NOT NULL CHECK (at BETWEEN 1000000000000 AND 100000000000000),
  PRIMARY KEY (source_id, at_offset)
);
CREATE TABLE IF NOT EXISTS steps (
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
CREATE TABLE IF NOT EXISTS timers (
  project TEXT NOT NULL,
  name TEXT NOT NULL,
  every BIGINT,
  fires_at BIGINT NOT NULL,
  action TEXT NOT NULL,
  agent TEXT,
  last_fired_at BIGINT,
  PRIMARY KEY (project, name)
);
CREATE TABLE IF NOT EXISTS tombstones (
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
CREATE TABLE IF NOT EXISTS tool_calls (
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
CREATE TABLE IF NOT EXISTS tool_kinds (
  tool TEXT NOT NULL,
  kind TEXT NOT NULL CHECK (kind IN ('read', 'write', 'run', 'search', 'web', 'spawn', 'message', 'mcp', 'other')),
  PRIMARY KEY (tool)
);
CREATE TABLE IF NOT EXISTS upkeep_settings (
  database TEXT NOT NULL CHECK (database = 'machine' OR database LIKE 'fleet-_%'),
  keep_days BIGINT NOT NULL CHECK (keep_days >= 0),
  keep_from TEXT NOT NULL,
  keep_config TEXT,
  sweep_every_ms BIGINT NOT NULL CHECK (sweep_every_ms > 0),
  edge_ok_days BIGINT NOT NULL CHECK (edge_ok_days >= 0),
  edge_failed_days BIGINT NOT NULL CHECK (edge_failed_days >= 0),
  max_bytes BIGINT NOT NULL CHECK (max_bytes >= 0),
  backup_to TEXT,
  backup_every_ms BIGINT CHECK (backup_every_ms >= 0),
  backup_keep BIGINT CHECK (backup_keep >= 0),
  set_at BIGINT NOT NULL,
  unread TEXT,
  PRIMARY KEY (database)
);
CREATE TABLE IF NOT EXISTS work (
  session_id TEXT NOT NULL,
  how TEXT NOT NULL CHECK (how IN ('dispatch', 'pr-link', 'branch', 'now-line')),
  from_at BIGINT NOT NULL CHECK (from_at BETWEEN 1000000000000 AND 100000000000000),
  to_at BIGINT CHECK (to_at IS NULL OR to_at >= from_at),
  ticket TEXT NOT NULL,
  source_id BIGINT NOT NULL,
  at_offset BIGINT NOT NULL,
  PRIMARY KEY (session_id, how, from_at)
);
CREATE TABLE IF NOT EXISTS work_items (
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
DO $$ BEGIN
  IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'account_windows_machine_fkey' AND conrelid = 'account_windows'::regclass) THEN
    ALTER TABLE account_windows ADD CONSTRAINT account_windows_machine_fkey FOREIGN KEY (machine) REFERENCES machines (machine) DEFERRABLE INITIALLY DEFERRED;
  END IF;
END $$;
DO $$ BEGIN
  IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'agent_state_machine_fkey' AND conrelid = 'agent_state'::regclass) THEN
    ALTER TABLE agent_state ADD CONSTRAINT agent_state_machine_fkey FOREIGN KEY (machine) REFERENCES machines (machine) DEFERRABLE INITIALLY DEFERRED;
  END IF;
END $$;
DO $$ BEGIN
  IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'agent_state_session_id_fkey' AND conrelid = 'agent_state'::regclass) THEN
    ALTER TABLE agent_state ADD CONSTRAINT agent_state_session_id_fkey FOREIGN KEY (session_id) REFERENCES sessions (id) DEFERRABLE INITIALLY DEFERRED;
  END IF;
END $$;
DO $$ BEGIN
  IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'agent_versions_machine_fkey' AND conrelid = 'agent_versions'::regclass) THEN
    ALTER TABLE agent_versions ADD CONSTRAINT agent_versions_machine_fkey FOREIGN KEY (machine) REFERENCES machines (machine) DEFERRABLE INITIALLY DEFERRED;
  END IF;
END $$;
DO $$ BEGIN
  IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'agent_versions_config_version_id_fkey' AND conrelid = 'agent_versions'::regclass) THEN
    ALTER TABLE agent_versions ADD CONSTRAINT agent_versions_config_version_id_fkey FOREIGN KEY (config_version_id) REFERENCES config_versions (id) DEFERRABLE INITIALLY DEFERRED;
  END IF;
END $$;
DO $$ BEGIN
  IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'anchors_machine_fkey' AND conrelid = 'anchors'::regclass) THEN
    ALTER TABLE anchors ADD CONSTRAINT anchors_machine_fkey FOREIGN KEY (machine) REFERENCES machines (machine) DEFERRABLE INITIALLY DEFERRED;
  END IF;
END $$;
DO $$ BEGIN
  IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'api_calls_step_id_fkey' AND conrelid = 'api_calls'::regclass) THEN
    ALTER TABLE api_calls ADD CONSTRAINT api_calls_step_id_fkey FOREIGN KEY (step_id) REFERENCES steps (id) DEFERRABLE INITIALLY DEFERRED;
  END IF;
END $$;
DO $$ BEGIN
  IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'api_calls_source_id_fkey' AND conrelid = 'api_calls'::regclass) THEN
    ALTER TABLE api_calls ADD CONSTRAINT api_calls_source_id_fkey FOREIGN KEY (source_id) REFERENCES sources (id) DEFERRABLE INITIALLY DEFERRED;
  END IF;
END $$;
DO $$ BEGIN
  IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'artifacts_run_id_fkey' AND conrelid = 'artifacts'::regclass) THEN
    ALTER TABLE artifacts ADD CONSTRAINT artifacts_run_id_fkey FOREIGN KEY (run_id) REFERENCES runs (id) DEFERRABLE INITIALLY DEFERRED;
  END IF;
END $$;
DO $$ BEGIN
  IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'artifacts_source_id_fkey' AND conrelid = 'artifacts'::regclass) THEN
    ALTER TABLE artifacts ADD CONSTRAINT artifacts_source_id_fkey FOREIGN KEY (source_id) REFERENCES sources (id) DEFERRABLE INITIALLY DEFERRED;
  END IF;
END $$;
DO $$ BEGIN
  IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'checkpoints_source_id_fkey' AND conrelid = 'checkpoints'::regclass) THEN
    ALTER TABLE checkpoints ADD CONSTRAINT checkpoints_source_id_fkey FOREIGN KEY (source_id) REFERENCES sources (id) DEFERRABLE INITIALLY DEFERRED;
  END IF;
END $$;
DO $$ BEGIN
  IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'claims_source_id_fkey' AND conrelid = 'claims'::regclass) THEN
    ALTER TABLE claims ADD CONSTRAINT claims_source_id_fkey FOREIGN KEY (source_id) REFERENCES sources (id) DEFERRABLE INITIALLY DEFERRED;
  END IF;
END $$;
DO $$ BEGIN
  IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'compactions_session_id_fkey' AND conrelid = 'compactions'::regclass) THEN
    ALTER TABLE compactions ADD CONSTRAINT compactions_session_id_fkey FOREIGN KEY (session_id) REFERENCES sessions (id) DEFERRABLE INITIALLY DEFERRED;
  END IF;
END $$;
DO $$ BEGIN
  IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'config_parts_config_version_id_fkey' AND conrelid = 'config_parts'::regclass) THEN
    ALTER TABLE config_parts ADD CONSTRAINT config_parts_config_version_id_fkey FOREIGN KEY (config_version_id) REFERENCES config_versions (id) DEFERRABLE INITIALLY DEFERRED;
  END IF;
END $$;
DO $$ BEGIN
  IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'cost_lines_step_id_fkey' AND conrelid = 'cost_lines'::regclass) THEN
    ALTER TABLE cost_lines ADD CONSTRAINT cost_lines_step_id_fkey FOREIGN KEY (step_id) REFERENCES steps (id) DEFERRABLE INITIALLY DEFERRED;
  END IF;
END $$;
DO $$ BEGIN
  IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'decisions_run_id_fkey' AND conrelid = 'decisions'::regclass) THEN
    ALTER TABLE decisions ADD CONSTRAINT decisions_run_id_fkey FOREIGN KEY (run_id) REFERENCES runs (id) DEFERRABLE INITIALLY DEFERRED;
  END IF;
END $$;
DO $$ BEGIN
  IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'decisions_tool_call_id_fkey' AND conrelid = 'decisions'::regclass) THEN
    ALTER TABLE decisions ADD CONSTRAINT decisions_tool_call_id_fkey FOREIGN KEY (tool_call_id) REFERENCES tool_calls (id) DEFERRABLE INITIALLY DEFERRED;
  END IF;
END $$;
DO $$ BEGIN
  IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'decisions_ledger_machine_ledger_seq_fkey' AND conrelid = 'decisions'::regclass) THEN
    ALTER TABLE decisions ADD CONSTRAINT decisions_ledger_machine_ledger_seq_fkey FOREIGN KEY (ledger_machine, ledger_seq) REFERENCES ledger (machine, seq) DEFERRABLE INITIALLY DEFERRED;
  END IF;
END $$;
DO $$ BEGIN
  IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'deliveries_action_id_fkey' AND conrelid = 'deliveries'::regclass) THEN
    ALTER TABLE deliveries ADD CONSTRAINT deliveries_action_id_fkey FOREIGN KEY (action_id) REFERENCES messages (action_id) DEFERRABLE INITIALLY DEFERRED;
  END IF;
END $$;
DO $$ BEGIN
  IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'deliveries_to_machine_fkey' AND conrelid = 'deliveries'::regclass) THEN
    ALTER TABLE deliveries ADD CONSTRAINT deliveries_to_machine_fkey FOREIGN KEY (to_machine) REFERENCES machines (machine) DEFERRABLE INITIALLY DEFERRED;
  END IF;
END $$;
DO $$ BEGIN
  IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'engine_runs_machine_fkey' AND conrelid = 'engine_runs'::regclass) THEN
    ALTER TABLE engine_runs ADD CONSTRAINT engine_runs_machine_fkey FOREIGN KEY (machine) REFERENCES machines (machine) DEFERRABLE INITIALLY DEFERRED;
  END IF;
END $$;
DO $$ BEGIN
  IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'events_run_id_fkey' AND conrelid = 'events'::regclass) THEN
    ALTER TABLE events ADD CONSTRAINT events_run_id_fkey FOREIGN KEY (run_id) REFERENCES runs (id) DEFERRABLE INITIALLY DEFERRED;
  END IF;
END $$;
DO $$ BEGIN
  IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'events_step_id_fkey' AND conrelid = 'events'::regclass) THEN
    ALTER TABLE events ADD CONSTRAINT events_step_id_fkey FOREIGN KEY (step_id) REFERENCES steps (id) DEFERRABLE INITIALLY DEFERRED;
  END IF;
END $$;
DO $$ BEGIN
  IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'events_source_id_fkey' AND conrelid = 'events'::regclass) THEN
    ALTER TABLE events ADD CONSTRAINT events_source_id_fkey FOREIGN KEY (source_id) REFERENCES sources (id) DEFERRABLE INITIALLY DEFERRED;
  END IF;
END $$;
DO $$ BEGIN
  IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'failures_session_id_fkey' AND conrelid = 'failures'::regclass) THEN
    ALTER TABLE failures ADD CONSTRAINT failures_session_id_fkey FOREIGN KEY (session_id) REFERENCES sessions (id) DEFERRABLE INITIALLY DEFERRED;
  END IF;
END $$;
DO $$ BEGIN
  IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'fleet_hosts_machine_fkey' AND conrelid = 'fleet_hosts'::regclass) THEN
    ALTER TABLE fleet_hosts ADD CONSTRAINT fleet_hosts_machine_fkey FOREIGN KEY (machine) REFERENCES machines (machine) DEFERRABLE INITIALLY DEFERRED;
  END IF;
END $$;
DO $$ BEGIN
  IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'fleet_orchestrator_machine_fkey' AND conrelid = 'fleet_orchestrator'::regclass) THEN
    ALTER TABLE fleet_orchestrator ADD CONSTRAINT fleet_orchestrator_machine_fkey FOREIGN KEY (machine) REFERENCES machines (machine) DEFERRABLE INITIALLY DEFERRED;
  END IF;
END $$;
DO $$ BEGIN
  IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'fleet_orchestrator_handed_from_fkey' AND conrelid = 'fleet_orchestrator'::regclass) THEN
    ALTER TABLE fleet_orchestrator ADD CONSTRAINT fleet_orchestrator_handed_from_fkey FOREIGN KEY (handed_from) REFERENCES machines (machine) DEFERRABLE INITIALLY DEFERRED;
  END IF;
END $$;
DO $$ BEGIN
  IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'job_runs_machine_fkey' AND conrelid = 'job_runs'::regclass) THEN
    ALTER TABLE job_runs ADD CONSTRAINT job_runs_machine_fkey FOREIGN KEY (machine) REFERENCES machines (machine) DEFERRABLE INITIALLY DEFERRED;
  END IF;
END $$;
DO $$ BEGIN
  IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'leases_run_id_fkey' AND conrelid = 'leases'::regclass) THEN
    ALTER TABLE leases ADD CONSTRAINT leases_run_id_fkey FOREIGN KEY (run_id) REFERENCES runs (id) DEFERRABLE INITIALLY DEFERRED;
  END IF;
END $$;
DO $$ BEGIN
  IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'ledger_machine_fkey' AND conrelid = 'ledger'::regclass) THEN
    ALTER TABLE ledger ADD CONSTRAINT ledger_machine_fkey FOREIGN KEY (machine) REFERENCES machines (machine) DEFERRABLE INITIALLY DEFERRED;
  END IF;
END $$;
DO $$ BEGIN
  IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'ledger_config_version_id_fkey' AND conrelid = 'ledger'::regclass) THEN
    ALTER TABLE ledger ADD CONSTRAINT ledger_config_version_id_fkey FOREIGN KEY (config_version_id) REFERENCES config_versions (id) DEFERRABLE INITIALLY DEFERRED;
  END IF;
END $$;
DO $$ BEGIN
  IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'machine_room_machine_fkey' AND conrelid = 'machine_room'::regclass) THEN
    ALTER TABLE machine_room ADD CONSTRAINT machine_room_machine_fkey FOREIGN KEY (machine) REFERENCES machines (machine) DEFERRABLE INITIALLY DEFERRED;
  END IF;
END $$;
DO $$ BEGIN
  IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'messages_from_session_id_fkey' AND conrelid = 'messages'::regclass) THEN
    ALTER TABLE messages ADD CONSTRAINT messages_from_session_id_fkey FOREIGN KEY (from_session_id) REFERENCES sessions (id) DEFERRABLE INITIALLY DEFERRED;
  END IF;
END $$;
DO $$ BEGIN
  IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'messages_action_id_fkey' AND conrelid = 'messages'::regclass) THEN
    ALTER TABLE messages ADD CONSTRAINT messages_action_id_fkey FOREIGN KEY (action_id) REFERENCES tool_calls (id) DEFERRABLE INITIALLY DEFERRED;
  END IF;
END $$;
DO $$ BEGIN
  IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'outbox_machine_fkey' AND conrelid = 'outbox'::regclass) THEN
    ALTER TABLE outbox ADD CONSTRAINT outbox_machine_fkey FOREIGN KEY (machine) REFERENCES machines (machine) DEFERRABLE INITIALLY DEFERRED;
  END IF;
END $$;
DO $$ BEGIN
  IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'proofs_run_id_fkey' AND conrelid = 'proofs'::regclass) THEN
    ALTER TABLE proofs ADD CONSTRAINT proofs_run_id_fkey FOREIGN KEY (run_id) REFERENCES runs (id) DEFERRABLE INITIALLY DEFERRED;
  END IF;
END $$;
DO $$ BEGIN
  IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'proofs_artifact_id_fkey' AND conrelid = 'proofs'::regclass) THEN
    ALTER TABLE proofs ADD CONSTRAINT proofs_artifact_id_fkey FOREIGN KEY (artifact_id) REFERENCES artifacts (id) DEFERRABLE INITIALLY DEFERRED;
  END IF;
END $$;
DO $$ BEGIN
  IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'proofs_source_id_fkey' AND conrelid = 'proofs'::regclass) THEN
    ALTER TABLE proofs ADD CONSTRAINT proofs_source_id_fkey FOREIGN KEY (source_id) REFERENCES sources (id) DEFERRABLE INITIALLY DEFERRED;
  END IF;
END $$;
DO $$ BEGIN
  IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'queue_machine_fkey' AND conrelid = 'queue'::regclass) THEN
    ALTER TABLE queue ADD CONSTRAINT queue_machine_fkey FOREIGN KEY (machine) REFERENCES machines (machine) DEFERRABLE INITIALLY DEFERRED;
  END IF;
END $$;
DO $$ BEGIN
  IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'runs_config_version_id_fkey' AND conrelid = 'runs'::regclass) THEN
    ALTER TABLE runs ADD CONSTRAINT runs_config_version_id_fkey FOREIGN KEY (config_version_id) REFERENCES config_versions (id) DEFERRABLE INITIALLY DEFERRED;
  END IF;
END $$;
DO $$ BEGIN
  IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'sessions_parent_session_id_fkey' AND conrelid = 'sessions'::regclass) THEN
    ALTER TABLE sessions ADD CONSTRAINT sessions_parent_session_id_fkey FOREIGN KEY (parent_session_id) REFERENCES sessions (id) DEFERRABLE INITIALLY DEFERRED;
  END IF;
END $$;
DO $$ BEGIN
  IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'sessions_source_id_fkey' AND conrelid = 'sessions'::regclass) THEN
    ALTER TABLE sessions ADD CONSTRAINT sessions_source_id_fkey FOREIGN KEY (source_id) REFERENCES sources (id) DEFERRABLE INITIALLY DEFERRED;
  END IF;
END $$;
DO $$ BEGIN
  IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'sources_machine_fkey' AND conrelid = 'sources'::regclass) THEN
    ALTER TABLE sources ADD CONSTRAINT sources_machine_fkey FOREIGN KEY (machine) REFERENCES machines (machine) DEFERRABLE INITIALLY DEFERRED;
  END IF;
END $$;
DO $$ BEGIN
  IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'steps_config_version_id_fkey' AND conrelid = 'steps'::regclass) THEN
    ALTER TABLE steps ADD CONSTRAINT steps_config_version_id_fkey FOREIGN KEY (config_version_id) REFERENCES config_versions (id) DEFERRABLE INITIALLY DEFERRED;
  END IF;
END $$;
DO $$ BEGIN
  IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'steps_run_id_fkey' AND conrelid = 'steps'::regclass) THEN
    ALTER TABLE steps ADD CONSTRAINT steps_run_id_fkey FOREIGN KEY (run_id) REFERENCES runs (id) DEFERRABLE INITIALLY DEFERRED;
  END IF;
END $$;
DO $$ BEGIN
  IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'steps_session_id_fkey' AND conrelid = 'steps'::regclass) THEN
    ALTER TABLE steps ADD CONSTRAINT steps_session_id_fkey FOREIGN KEY (session_id) REFERENCES sessions (id) DEFERRABLE INITIALLY DEFERRED;
  END IF;
END $$;
DO $$ BEGIN
  IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'tombstones_ledger_machine_ledger_seq_fkey' AND conrelid = 'tombstones'::regclass) THEN
    ALTER TABLE tombstones ADD CONSTRAINT tombstones_ledger_machine_ledger_seq_fkey FOREIGN KEY (ledger_machine, ledger_seq) REFERENCES ledger (machine, seq) DEFERRABLE INITIALLY DEFERRED;
  END IF;
END $$;
DO $$ BEGIN
  IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'tool_calls_api_call_id_fkey' AND conrelid = 'tool_calls'::regclass) THEN
    ALTER TABLE tool_calls ADD CONSTRAINT tool_calls_api_call_id_fkey FOREIGN KEY (api_call_id) REFERENCES api_calls (id) DEFERRABLE INITIALLY DEFERRED;
  END IF;
END $$;
DO $$ BEGIN
  IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'tool_calls_source_id_fkey' AND conrelid = 'tool_calls'::regclass) THEN
    ALTER TABLE tool_calls ADD CONSTRAINT tool_calls_source_id_fkey FOREIGN KEY (source_id) REFERENCES sources (id) DEFERRABLE INITIALLY DEFERRED;
  END IF;
END $$;
DO $$ BEGIN
  IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'work_items_source_id_fkey' AND conrelid = 'work_items'::regclass) THEN
    ALTER TABLE work_items ADD CONSTRAINT work_items_source_id_fkey FOREIGN KEY (source_id) REFERENCES sources (id) DEFERRABLE INITIALLY DEFERRED;
  END IF;
END $$;
