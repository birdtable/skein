CREATE TABLE IF NOT EXISTS account_windows (
  machine VARCHAR NOT NULL,
  account VARCHAR NOT NULL,
  limit_window VARCHAR NOT NULL,
  used_pct DOUBLE,
  resets_at TIMESTAMPTZ,
  since TIMESTAMPTZ NOT NULL,
  read_since TIMESTAMPTZ,
  unread VARCHAR,
  PRIMARY KEY (machine, account, limit_window)
);
CREATE TABLE IF NOT EXISTS agent_configs (
  project VARCHAR NOT NULL,
  agent VARCHAR NOT NULL,
  kind VARCHAR NOT NULL CHECK (kind IN ('effective', 'version')),
  key VARCHAR NOT NULL,
  body JSON NOT NULL,
  "at" TIMESTAMPTZ NOT NULL,
  PRIMARY KEY (project, agent, kind, key)
);
CREATE TABLE IF NOT EXISTS agent_shown (
  project VARCHAR NOT NULL,
  agent VARCHAR NOT NULL,
  state VARCHAR,
  state_why VARCHAR,
  state_note VARCHAR,
  state_asks VARCHAR,
  state_source VARCHAR,
  state_since TIMESTAMPTZ,
  state_at TIMESTAMPTZ,
  context_used BIGINT CHECK (context_used >= 0),
  context_limit BIGINT CHECK (context_limit > 0),
  context_why VARCHAR,
  context_at TIMESTAMPTZ,
  dirty BIGINT CHECK (dirty >= 0),
  unpushed BIGINT CHECK (unpushed >= 0),
  work_why VARCHAR,
  work_at TIMESTAMPTZ,
  need VARCHAR,
  need_why VARCHAR,
  need_at TIMESTAMPTZ,
  pane VARCHAR,
  pane_exit BIGINT,
  pane_why VARCHAR,
  pane_started TIMESTAMPTZ,
  pane_at TIMESTAMPTZ,
  PRIMARY KEY (project, agent)
);
CREATE TABLE IF NOT EXISTS agent_state (
  project VARCHAR NOT NULL,
  agent VARCHAR NOT NULL,
  machine VARCHAR NOT NULL,
  state VARCHAR NOT NULL CHECK (state IN ('running', 'parked', 'stopped')),
  session_id VARCHAR,
  launcher VARCHAR NOT NULL,
  since TIMESTAMPTZ NOT NULL,
  seen_at TIMESTAMPTZ NOT NULL,
  wake_at TIMESTAMPTZ,
  PRIMARY KEY (project, agent)
);
CREATE TABLE IF NOT EXISTS agent_versions (
  machine VARCHAR NOT NULL,
  project VARCHAR NOT NULL,
  agent VARCHAR NOT NULL,
  from_at TIMESTAMPTZ NOT NULL,
  to_at TIMESTAMPTZ,
  kind VARCHAR,
  team VARCHAR,
  reports_to VARCHAR,
  runtime VARCHAR,
  model VARCHAR,
  effort VARCHAR,
  account VARCHAR,
  config_version_id VARCHAR,
  native JSON,
  PRIMARY KEY (machine, project, agent, from_at)
);
CREATE TABLE IF NOT EXISTS anchors (
  machine VARCHAR NOT NULL,
  anchored_at TIMESTAMPTZ NOT NULL,
  seq BIGINT NOT NULL,
  hash BLOB NOT NULL,
  anchor_kind VARCHAR NOT NULL,
  receipt_pointer VARCHAR,
  reason VARCHAR CHECK ((reason IS NULL) = (receipt_pointer IS NOT NULL)),
  PRIMARY KEY (machine, anchored_at)
);
CREATE TABLE IF NOT EXISTS api_calls (
  id VARCHAR NOT NULL,
  step_id VARCHAR,
  session_id VARCHAR NOT NULL,
  seq BIGINT NOT NULL,
  "at" TIMESTAMPTZ NOT NULL,
  model VARCHAR,
  requested_model VARCHAR,
  effort VARCHAR,
  stop_reason VARCHAR,
  duration_ms BIGINT,
  tokens_in BIGINT,
  tokens_out BIGINT,
  reasoning_out BIGINT,
  cache_read BIGINT,
  cache_write BIGINT,
  native JSON,
  vendor_units JSON,
  billing_basis VARCHAR,
  machine VARCHAR NOT NULL,
  endpoint VARCHAR,
  source_id BIGINT NOT NULL,
  at_offset BIGINT NOT NULL,
  disputed BOOLEAN DEFAULT false NOT NULL,
  PRIMARY KEY (id)
);
CREATE TABLE IF NOT EXISTS app_looks (
  project VARCHAR NOT NULL,
  looked_at TIMESTAMPTZ NOT NULL,
  PRIMARY KEY (project)
);
CREATE TABLE IF NOT EXISTS artifacts (
  id VARCHAR NOT NULL,
  run_id VARCHAR,
  session_id VARCHAR,
  kind VARCHAR NOT NULL,
  external_system VARCHAR,
  external_id VARCHAR,
  external_version VARCHAR,
  digest VARCHAR,
  pointer VARCHAR,
  "at" TIMESTAMPTZ NOT NULL,
  class VARCHAR DEFAULT 'full' NOT NULL CHECK (class IN ('full', 'redacted', 'hash', 'pointer')),
  source_id BIGINT NOT NULL,
  at_offset BIGINT NOT NULL,
  native JSON,
  disputed BOOLEAN DEFAULT false NOT NULL,
  PRIMARY KEY (id)
);
CREATE TABLE IF NOT EXISTS backgrounds (
  action_id VARCHAR NOT NULL,
  session_id VARCHAR,
  kind VARCHAR NOT NULL CHECK (kind IN ('shell', 'monitor', 'workflow', 'subagent')),
  what VARCHAR,
  "at" TIMESTAMPTZ NOT NULL CHECK (epoch_ms("at") BETWEEN 1000000000000 AND 100000000000000),
  ended_at TIMESTAMPTZ CHECK (ended_at IS NULL OR ended_at >= "at"),
  status VARCHAR NOT NULL,
  tokens BIGINT CHECK (tokens IS NULL OR tokens >= 0),
  async BOOLEAN DEFAULT false NOT NULL,
  task_id VARCHAR,
  source_id BIGINT NOT NULL,
  at_offset BIGINT NOT NULL,
  PRIMARY KEY (action_id)
);
CREATE TABLE IF NOT EXISTS bindings (
  project VARCHAR NOT NULL,
  agent VARCHAR NOT NULL,
  session_id VARCHAR NOT NULL,
  transcript VARCHAR,
  cwd VARCHAR,
  pid BIGINT,
  pid_start VARCHAR,
  source VARCHAR,
  config VARCHAR,
  home VARCHAR,
  account VARCHAR,
  account_by VARCHAR CHECK (account_by IN ('command', 'roster')),
  run_id VARCHAR,
  "at" TIMESTAMPTZ NOT NULL,
  step BIGINT DEFAULT 0 NOT NULL CHECK (step >= 0),
  in_turn BOOLEAN DEFAULT false NOT NULL,
  PRIMARY KEY (project, agent)
);
CREATE TABLE IF NOT EXISTS checkpoints (
  source_id BIGINT NOT NULL,
  format BIGINT NOT NULL,
  state BLOB NOT NULL CHECK (octet_length(state) <= 262144),
  state_sum BLOB NOT NULL,
  PRIMARY KEY (source_id)
);
CREATE TABLE IF NOT EXISTS ci_waits (
  project VARCHAR NOT NULL,
  agent VARCHAR NOT NULL,
  repo VARCHAR NOT NULL,
  run VARCHAR NOT NULL,
  ref VARCHAR NOT NULL,
  since TIMESTAMPTZ NOT NULL,
  until TIMESTAMPTZ NOT NULL,
  created_at TIMESTAMPTZ,
  PRIMARY KEY (project, agent, repo, run, ref)
);
CREATE TABLE IF NOT EXISTS claims (
  entity_kind VARCHAR NOT NULL,
  entity_id VARCHAR NOT NULL,
  field VARCHAR NOT NULL,
  source_id BIGINT NOT NULL,
  at_offset BIGINT NOT NULL,
  value VARCHAR NOT NULL,
  confidence VARCHAR NOT NULL CHECK (confidence IN ('exact', 'derived', 'apportioned', 'declared', 'guessed')),
  "at" TIMESTAMPTZ NOT NULL,
  PRIMARY KEY (entity_kind, entity_id, field, source_id, at_offset)
);
CREATE TABLE IF NOT EXISTS compactions (
  source_id BIGINT NOT NULL,
  at_offset BIGINT NOT NULL,
  session_id VARCHAR NOT NULL,
  "at" TIMESTAMPTZ NOT NULL,
  trigger VARCHAR,
  pre_tokens BIGINT,
  post_tokens BIGINT,
  dropped BIGINT,
  step_id VARCHAR,
  run_id VARCHAR,
  PRIMARY KEY (source_id, at_offset)
);
CREATE TABLE IF NOT EXISTS config_parts (
  config_version_id VARCHAR NOT NULL,
  part_kind VARCHAR NOT NULL,
  name VARCHAR NOT NULL,
  digest VARCHAR,
  level VARCHAR,
  mode VARCHAR,
  value_digest VARCHAR,
  PRIMARY KEY (config_version_id, part_kind, name)
);
CREATE TABLE IF NOT EXISTS config_starts (
  project VARCHAR NOT NULL,
  agent VARCHAR NOT NULL,
  key VARCHAR NOT NULL,
  flags VARCHAR,
  "at" TIMESTAMPTZ NOT NULL,
  PRIMARY KEY (project, agent)
);
CREATE TABLE IF NOT EXISTS config_versions (
  id VARCHAR NOT NULL,
  project VARCHAR,
  agent VARCHAR,
  roster_version_id VARCHAR,
  template_name VARCHAR,
  template_version VARCHAR,
  template_digest VARCHAR,
  runtime VARCHAR,
  runtime_version VARCHAR,
  model VARCHAR,
  effort VARCHAR,
  skein_version VARCHAR,
  machine_profile VARCHAR,
  first_seen_at TIMESTAMPTZ NOT NULL,
  last_seen_at TIMESTAMPTZ NOT NULL,
  stored_at VARCHAR,
  PRIMARY KEY (id)
);
CREATE TABLE IF NOT EXISTS content (
  digest VARCHAR NOT NULL CHECK (digest GLOB '[0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f][0-9a-f]'),
  bytes BLOB NOT NULL CHECK (octet_length(bytes) BETWEEN 1 AND 67108864),
  PRIMARY KEY (digest)
);
CREATE TABLE IF NOT EXISTS cost_lines (
  step_id VARCHAR NOT NULL,
  cause_kind VARCHAR NOT NULL CHECK (cause_kind IN ('work', 'engine', 'team')),
  cause_ref VARCHAR DEFAULT '' NOT NULL,
  tokens_in BIGINT DEFAULT 0 NOT NULL,
  tokens_out BIGINT DEFAULT 0 NOT NULL,
  cache_read BIGINT DEFAULT 0 NOT NULL,
  cache_write BIGINT DEFAULT 0 NOT NULL,
  turns BIGINT DEFAULT 0 NOT NULL,
  ms BIGINT DEFAULT 0 NOT NULL,
  method VARCHAR NOT NULL CHECK (method IN ('exact', 'measured', 'apportioned', 'estimated')),
  basis VARCHAR,
  vendor_units JSON,
  price_version VARCHAR,
  cost_usd DECIMAL(18, 9),
  PRIMARY KEY (step_id, cause_kind, cause_ref)
);
CREATE TABLE IF NOT EXISTS database_sizes (
  machine VARCHAR NOT NULL,
  database VARCHAR NOT NULL,
  day TIMESTAMPTZ NOT NULL,
  measured_at TIMESTAMPTZ NOT NULL,
  bytes BIGINT CHECK (bytes >= 0),
  unread VARCHAR CHECK ((bytes IS NULL) <> (unread IS NULL)),
  PRIMARY KEY (machine, database, day)
);
CREATE TABLE IF NOT EXISTS decisions (
  id VARCHAR NOT NULL,
  run_id VARCHAR,
  step_id VARCHAR,
  tool_call_id VARCHAR,
  kind VARCHAR NOT NULL CHECK (kind IN ('guard', 'approval', 'answer', 'oversight', 'park', 'stop', 'release')),
  "by" VARCHAR NOT NULL,
  rule_key VARCHAR,
  hook_name VARCHAR,
  outcome VARCHAR NOT NULL CHECK (outcome IN ('allow', 'deny', 'approve', 'reject', 'answered', 'unread')),
  reason_code VARCHAR,
  bound_to VARCHAR,
  asked_at TIMESTAMPTZ,
  decided_at TIMESTAMPTZ,
  source_id BIGINT NOT NULL,
  ledger_machine VARCHAR,
  ledger_seq BIGINT,
  disputed BOOLEAN DEFAULT false NOT NULL,
  digest VARCHAR,
  opinion VARCHAR,
  PRIMARY KEY (id)
);
CREATE TABLE IF NOT EXISTS deliveries (
  project VARCHAR NOT NULL,
  action_id VARCHAR NOT NULL,
  to_agent VARCHAR NOT NULL,
  to_machine VARCHAR,
  state VARCHAR NOT NULL CHECK (state IN ('waiting', 'delivered', 'held')),
  attempts BIGINT DEFAULT 0 NOT NULL CHECK (attempts >= 0),
  next_try_at TIMESTAMPTZ,
  PRIMARY KEY (project, action_id, to_agent)
);
CREATE TABLE IF NOT EXISTS engine_fleets (
  name VARCHAR NOT NULL,
  roster VARCHAR NOT NULL CHECK (roster LIKE '/%' OR roster LIKE '_:%'),
  env JSON NOT NULL,
  handed_at TIMESTAMPTZ NOT NULL,
  PRIMARY KEY (name)
);
CREATE TABLE IF NOT EXISTS engine_runs (
  machine VARCHAR NOT NULL,
  started_at TIMESTAMPTZ NOT NULL,
  started_by VARCHAR NOT NULL CHECK (started_by IN ('service', 'hand')),
  last_seen_at TIMESTAMPTZ NOT NULL,
  stopped_at TIMESTAMPTZ,
  stop_reason VARCHAR CHECK (stop_reason IN ('signal', 'command', 'replaced', 'failed')),
  rested BOOLEAN DEFAULT false NOT NULL,
  PRIMARY KEY (machine, started_at)
);
CREATE TABLE IF NOT EXISTS events (
  id VARCHAR NOT NULL,
  source_id BIGINT,
  at_offset BIGINT,
  "at" TIMESTAMPTZ NOT NULL,
  session_id VARCHAR,
  step_id VARCHAR,
  run_id VARCHAR,
  project VARCHAR,
  agent VARCHAR,
  kind VARCHAR NOT NULL,
  native VARCHAR,
  src VARCHAR NOT NULL,
  hook_name VARCHAR,
  fields JSON CHECK (length(fields) <= 8192),
  config_version_id VARCHAR,
  machine VARCHAR,
  cwd VARCHAR,
  start_id VARCHAR,
  instance_of VARCHAR,
  runtime VARCHAR,
  runtime_version VARCHAR,
  pid BIGINT,
  pid_start VARCHAR,
  data_digest VARCHAR,
  data_bytes BIGINT CHECK (data_bytes >= 0),
  PRIMARY KEY (id)
);
CREATE TABLE IF NOT EXISTS facts (
  seq BIGINT NOT NULL,
  entity VARCHAR NOT NULL,
  field VARCHAR NOT NULL,
  value VARCHAR NOT NULL,
  source VARCHAR NOT NULL,
  read_at TIMESTAMPTZ NOT NULL,
  PRIMARY KEY (entity, field, source, read_at)
);
CREATE TABLE IF NOT EXISTS failures (
  source_id BIGINT NOT NULL,
  at_offset BIGINT NOT NULL,
  session_id VARCHAR NOT NULL,
  "at" TIMESTAMPTZ NOT NULL,
  kind VARCHAR NOT NULL CHECK (kind IN ('api_error', 'rate_limit', 'overloaded', 'refused')),
  detail VARCHAR,
  step_id VARCHAR,
  run_id VARCHAR,
  PRIMARY KEY (source_id, at_offset)
);
CREATE TABLE IF NOT EXISTS fleet_hosts (
  project VARCHAR NOT NULL,
  machine VARCHAR NOT NULL,
  role VARCHAR NOT NULL CHECK (role IN ('orchestrates', 'hosts')),
  skein_version VARCHAR NOT NULL,
  protocol_version BIGINT NOT NULL CHECK (protocol_version > 0),
  link VARCHAR NOT NULL CHECK (link IN ('ssh', 'tailnet', 'server')),
  last_seen_at TIMESTAMPTZ NOT NULL,
  PRIMARY KEY (project, machine)
);
CREATE TABLE IF NOT EXISTS fleet_orchestrator (
  project VARCHAR NOT NULL,
  place VARCHAR NOT NULL CHECK (place IN ('machine', 'server')),
  machine VARCHAR,
  since TIMESTAMPTZ NOT NULL,
  handed_from VARCHAR,
  protocol_version BIGINT NOT NULL CHECK (protocol_version > 0),
  PRIMARY KEY (project)
);
CREATE TABLE IF NOT EXISTS given_approvals (
  project VARCHAR NOT NULL,
  decision_id VARCHAR NOT NULL,
  outcome VARCHAR NOT NULL,
  bound_to VARCHAR,
  given_at TIMESTAMPTZ NOT NULL,
  PRIMARY KEY (project, decision_id)
);
CREATE TABLE IF NOT EXISTS given_config (
  project VARCHAR NOT NULL,
  agent VARCHAR NOT NULL,
  config_version_id VARCHAR NOT NULL,
  effective JSON NOT NULL,
  given_at TIMESTAMPTZ NOT NULL,
  PRIMARY KEY (project, agent)
);
CREATE TABLE IF NOT EXISTS given_leases (
  project VARCHAR NOT NULL,
  scope_kind VARCHAR NOT NULL,
  scope VARCHAR NOT NULL,
  agent VARCHAR NOT NULL,
  given_at TIMESTAMPTZ NOT NULL,
  PRIMARY KEY (project, scope_kind, scope)
);
CREATE TABLE IF NOT EXISTS given_limits (
  project VARCHAR NOT NULL,
  name VARCHAR NOT NULL,
  amount BIGINT NOT NULL CHECK (amount >= 0),
  given_at TIMESTAMPTZ NOT NULL,
  PRIMARY KEY (project, name)
);
CREATE TABLE IF NOT EXISTS given_scopes (
  project VARCHAR NOT NULL,
  pattern VARCHAR NOT NULL,
  external_id VARCHAR NOT NULL,
  scope JSON NOT NULL,
  given_at TIMESTAMPTZ NOT NULL,
  PRIMARY KEY (project, pattern, external_id)
);
CREATE TABLE IF NOT EXISTS holds (
  project VARCHAR NOT NULL,
  agent VARCHAR NOT NULL,
  held_by VARCHAR NOT NULL,
  "at" TIMESTAMPTZ NOT NULL,
  reason VARCHAR CHECK (reason IN ('asleep', 'parked')),
  made_for VARCHAR,
  PRIMARY KEY (project, agent)
);
CREATE TABLE IF NOT EXISTS host_queue (
  project VARCHAR NOT NULL,
  machine VARCHAR NOT NULL,
  agent VARCHAR NOT NULL,
  waits_for VARCHAR NOT NULL CHECK (waits_for IN ('place', 'memory', 'login')),
  reason VARCHAR NOT NULL,
  since TIMESTAMPTZ NOT NULL,
  PRIMARY KEY (project, machine, agent)
);
CREATE TABLE IF NOT EXISTS host_timers (
  project VARCHAR NOT NULL,
  machine VARCHAR NOT NULL,
  agent VARCHAR NOT NULL,
  kind VARCHAR NOT NULL CHECK (kind IN ('wake', 'park_idle', 'ttl', 'deliver_retry', 'crash_pause', 'cut_off_hold')),
  ref VARCHAR NOT NULL,
  fires_at TIMESTAMPTZ NOT NULL,
  set_at TIMESTAMPTZ NOT NULL,
  attempts BIGINT DEFAULT 0 NOT NULL CHECK (attempts >= 0),
  PRIMARY KEY (project, machine, agent, kind, ref)
);
CREATE TABLE IF NOT EXISTS inbox (
  project VARCHAR NOT NULL,
  machine VARCHAR NOT NULL,
  agent VARCHAR NOT NULL,
  id VARCHAR NOT NULL,
  from_agent VARCHAR NOT NULL,
  text VARCHAR NOT NULL,
  quiet BOOLEAN DEFAULT false NOT NULL,
  ticket VARCHAR,
  seen VARCHAR,
  hold VARCHAR,
  seq BIGINT NOT NULL,
  "at" TIMESTAMPTZ NOT NULL,
  handed_at TIMESTAMPTZ,
  taken_at TIMESTAMPTZ,
  dropped_why VARCHAR,
  PRIMARY KEY (project, machine, agent, id)
);
CREATE TABLE IF NOT EXISTS incidents (
  id VARCHAR NOT NULL,
  kind VARCHAR NOT NULL,
  severity VARCHAR NOT NULL,
  status VARCHAR NOT NULL CHECK (status IN ('candidate', 'confirmed', 'dismissed')),
  run_id VARCHAR,
  decision_ids VARCHAR[],
  event_ids JSON,
  detected_at TIMESTAMPTZ NOT NULL,
  confirmed_by VARCHAR,
  confirmed_at TIMESTAMPTZ,
  reason VARCHAR,
  classified_major_at TIMESTAMPTZ,
  initial_due_at TIMESTAMPTZ,
  initial_sent_at TIMESTAMPTZ,
  intermediate_due_at TIMESTAMPTZ,
  intermediate_sent_at TIMESTAMPTZ,
  final_due_at TIMESTAMPTZ,
  final_sent_at TIMESTAMPTZ,
  PRIMARY KEY (id)
);
CREATE TABLE IF NOT EXISTS instances (
  project VARCHAR NOT NULL,
  name VARCHAR NOT NULL,
  kind VARCHAR NOT NULL,
  parent VARCHAR NOT NULL,
  team VARCHAR,
  task VARCHAR,
  "at" TIMESTAMPTZ NOT NULL,
  PRIMARY KEY (project, name)
);
CREATE TABLE IF NOT EXISTS job_runs (
  machine VARCHAR NOT NULL,
  job VARCHAR NOT NULL,
  slot BIGINT NOT NULL CHECK (slot >= 0),
  started_at TIMESTAMPTZ NOT NULL,
  queued_at TIMESTAMPTZ NOT NULL CHECK (queued_at <= started_at),
  ended_at TIMESTAMPTZ CHECK (ended_at >= started_at),
  exit BIGINT,
  project VARCHAR,
  agent VARCHAR,
  kind VARCHAR,
  priority BIGINT NOT NULL,
  command VARCHAR NOT NULL,
  load_start DOUBLE CHECK (load_start >= 0),
  load_end DOUBLE CHECK (load_end >= 0),
  pressure_start VARCHAR,
  pressure_end VARCHAR,
  cpu_s DOUBLE CHECK (cpu_s >= 0),
  rss_peak BIGINT CHECK (rss_peak >= 0),
  load_max DOUBLE CHECK (load_max >= 0),
  load_mean DOUBLE CHECK (load_mean >= 0),
  load_suspect BOOLEAN DEFAULT false NOT NULL,
  tree VARCHAR,
  proves VARCHAR,
  PRIMARY KEY (machine, job, slot, started_at)
);
CREATE TABLE IF NOT EXISTS job_takes (
  source_id BIGINT NOT NULL,
  at_offset BIGINT NOT NULL,
  project VARCHAR,
  "by" VARCHAR,
  job VARCHAR NOT NULL,
  command VARCHAR NOT NULL,
  started_at TIMESTAMPTZ NOT NULL CHECK (epoch_ms(started_at) BETWEEN 1000000000000 AND 100000000000000),
  ended_at TIMESTAMPTZ NOT NULL CHECK (ended_at >= started_at),
  waited_s BIGINT NOT NULL CHECK (waited_s >= 0),
  PRIMARY KEY (source_id, at_offset)
);
CREATE TABLE IF NOT EXISTS launches (
  project VARCHAR NOT NULL,
  agent VARCHAR NOT NULL,
  session_id VARCHAR NOT NULL,
  "at" TIMESTAMPTZ NOT NULL,
  PRIMARY KEY (project, agent)
);
CREATE TABLE IF NOT EXISTS leases (
  project VARCHAR NOT NULL,
  scope_kind VARCHAR NOT NULL,
  scope VARCHAR NOT NULL,
  from_at TIMESTAMPTZ NOT NULL,
  agent VARCHAR NOT NULL,
  run_id VARCHAR,
  to_at TIMESTAMPTZ,
  released_by VARCHAR,
  PRIMARY KEY (project, scope_kind, scope, from_at)
);
CREATE TABLE IF NOT EXISTS ledger (
  machine VARCHAR NOT NULL,
  seq BIGINT NOT NULL,
  "at" TIMESTAMPTZ NOT NULL,
  project VARCHAR,
  agent VARCHAR,
  run_id VARCHAR,
  action VARCHAR NOT NULL,
  reason VARCHAR,
  "by" VARCHAR,
  config_version_id VARCHAR,
  payload_digest BLOB,
  prev_hash BLOB,
  hash BLOB,
  class VARCHAR DEFAULT 'full' NOT NULL CHECK (class IN ('full', 'redacted', 'hash', 'pointer')),
  region VARCHAR,
  tenant VARCHAR,
  source_id BIGINT,
  at_offset BIGINT,
  PRIMARY KEY (machine, seq)
);
CREATE TABLE IF NOT EXISTS links (
  entity_kind VARCHAR NOT NULL,
  entity_id VARCHAR NOT NULL,
  system VARCHAR NOT NULL,
  external_id VARCHAR NOT NULL,
  relation VARCHAR NOT NULL CHECK (relation IN ('worked_on', 'opened', 'merged', 'ran', 'deployed', 'reviewed', 'commented')),
  "at" TIMESTAMPTZ NOT NULL,
  external_version VARCHAR,
  source_id BIGINT NOT NULL,
  PRIMARY KEY (entity_kind, entity_id, system, external_id)
);
CREATE TABLE IF NOT EXISTS machine_room (
  machine VARCHAR NOT NULL,
  resource VARCHAR NOT NULL CHECK (resource IN ('memory', 'job_slot', 'login')),
  holder VARCHAR NOT NULL,
  project VARCHAR,
  amount BIGINT NOT NULL CHECK (amount >= 0),
  since TIMESTAMPTZ NOT NULL,
  queue VARCHAR,
  slot BIGINT,
  job VARCHAR,
  agent VARCHAR,
  kind VARCHAR,
  priority BIGINT,
  pid BIGINT,
  command VARCHAR,
  read_since TIMESTAMPTZ,
  unread VARCHAR,
  PRIMARY KEY (machine, resource, holder)
);
CREATE TABLE IF NOT EXISTS machines (
  machine VARCHAR NOT NULL,
  region VARCHAR,
  tenant VARCHAR,
  first_seen_at TIMESTAMPTZ NOT NULL,
  last_seen_at TIMESTAMPTZ NOT NULL,
  declared JSON,
  PRIMARY KEY (machine)
);
CREATE TABLE IF NOT EXISTS messages (
  action_id VARCHAR NOT NULL,
  from_session_id VARCHAR,
  to_session_id VARCHAR,
  to_channel VARCHAR,
  delivered_at TIMESTAMPTZ,
  answered_at TIMESTAMPTZ,
  bytes BIGINT NOT NULL CHECK (bytes >= 0),
  held BOOLEAN DEFAULT false NOT NULL,
  thread VARCHAR,
  native JSON,
  PRIMARY KEY (action_id)
);
CREATE TABLE IF NOT EXISTS meta (
  key VARCHAR NOT NULL,
  value VARCHAR NOT NULL,
  PRIMARY KEY (key)
);
CREATE TABLE IF NOT EXISTS notices (
  project VARCHAR NOT NULL,
  ask VARCHAR NOT NULL,
  step BIGINT NOT NULL CHECK (step >= 0),
  channel VARCHAR NOT NULL,
  recipient VARCHAR NOT NULL,
  kind VARCHAR NOT NULL CHECK (kind IN ('info', 'ask', 'approval')),
  agent VARCHAR NOT NULL,
  line VARCHAR NOT NULL,
  state VARCHAR NOT NULL CHECK (state IN ('held', 'sent', 'failed', 'cut', 'closed')),
  due_at TIMESTAMPTZ NOT NULL,
  sent_at TIMESTAMPTZ,
  closed_at TIMESTAMPTZ,
  created_at TIMESTAMPTZ NOT NULL,
  attempts BIGINT NOT NULL CHECK (attempts >= 0),
  last_error VARCHAR,
  tried_at TIMESTAMPTZ,
  failing_since TIMESTAMPTZ,
  PRIMARY KEY (project, ask, step, channel, recipient)
);
CREATE TABLE IF NOT EXISTS now_lines (
  source_id BIGINT NOT NULL,
  at_offset BIGINT NOT NULL,
  "at" TIMESTAMPTZ NOT NULL CHECK (epoch_ms("at") BETWEEN 1000000000000 AND 100000000000000),
  project VARCHAR NOT NULL,
  agent VARCHAR NOT NULL,
  ticket VARCHAR,
  PRIMARY KEY (source_id, at_offset)
);
CREATE TABLE IF NOT EXISTS now_work (
  session_id VARCHAR NOT NULL,
  project VARCHAR NOT NULL,
  agent VARCHAR NOT NULL,
  from_at TIMESTAMPTZ NOT NULL CHECK (epoch_ms(from_at) BETWEEN 1000000000000 AND 100000000000000),
  to_at TIMESTAMPTZ CHECK (to_at IS NULL OR to_at >= from_at),
  ticket VARCHAR NOT NULL,
  source_id BIGINT NOT NULL,
  at_offset BIGINT NOT NULL,
  PRIMARY KEY (session_id, source_id, at_offset)
);
CREATE TABLE IF NOT EXISTS outbox (
  project VARCHAR NOT NULL,
  id VARCHAR NOT NULL,
  machine VARCHAR NOT NULL,
  from_agent VARCHAR NOT NULL,
  to_agent VARCHAR NOT NULL,
  text VARCHAR NOT NULL,
  thread VARCHAR,
  ticket VARCHAR,
  "at" TIMESTAMPTZ NOT NULL,
  PRIMARY KEY (project, id)
);
CREATE TABLE IF NOT EXISTS outcomes (
  ticket VARCHAR NOT NULL,
  "at" TIMESTAMPTZ NOT NULL CHECK (epoch_ms("at") BETWEEN 1000000000000 AND 100000000000000),
  kind VARCHAR NOT NULL CHECK (kind IN ('pr_opened', 'refused', 'proven', 'failed_gate', 'merged', 'reverted', 'closed_unmerged')),
  ref VARCHAR DEFAULT '' NOT NULL,
  machine VARCHAR NOT NULL,
  source_id BIGINT NOT NULL,
  at_offset BIGINT NOT NULL,
  PRIMARY KEY (ticket, "at", kind, ref)
);
CREATE TABLE IF NOT EXISTS prices (
  model VARCHAR NOT NULL,
  from_day VARCHAR NOT NULL CHECK (from_day GLOB '[0-9][0-9][0-9][0-9]-[0-9][0-9]-[0-9][0-9]'),
  currency VARCHAR DEFAULT 'USD' NOT NULL,
  per_mtok_in DECIMAL(18, 9),
  per_mtok_out DECIMAL(18, 9),
  per_mtok_cache_read DECIMAL(18, 9),
  per_mtok_cache_5m DECIMAL(18, 9),
  per_mtok_cache_1h DECIMAL(18, 9),
  per_mtok_in_long DECIMAL(18, 9),
  per_mtok_out_long DECIMAL(18, 9),
  per_search DECIMAL(18, 9),
  version VARCHAR,
  PRIMARY KEY (model, from_day)
);
CREATE TABLE IF NOT EXISTS probe_runs (
  project VARCHAR NOT NULL,
  name VARCHAR NOT NULL,
  last_run_at TIMESTAMPTZ NOT NULL,
  failing_since TIMESTAMPTZ,
  code BIGINT NOT NULL,
  output VARCHAR NOT NULL,
  unread BIGINT NOT NULL CHECK (unread >= 0),
  why VARCHAR NOT NULL,
  PRIMARY KEY (project, name)
);
CREATE TABLE IF NOT EXISTS projects (
  name VARCHAR NOT NULL,
  roster VARCHAR NOT NULL CHECK (roster LIKE '/%' OR roster LIKE '_:%'),
  registered_at TIMESTAMPTZ NOT NULL,
  PRIMARY KEY (name)
);
CREATE TABLE IF NOT EXISTS proofs (
  id VARCHAR NOT NULL,
  run_id VARCHAR,
  artifact_id VARCHAR,
  tree_digest VARCHAR,
  claim VARCHAR NOT NULL,
  verdict VARCHAR NOT NULL,
  checker_kind VARCHAR NOT NULL CHECK (checker_kind IN ('agent', 'ci', 'rule', 'person', 'holdout')),
  checker_id VARCHAR,
  checker_config_version_id VARCHAR,
  independent BOOLEAN DEFAULT false NOT NULL,
  evidence_pointer VARCHAR,
  "at" TIMESTAMPTZ NOT NULL,
  source_id BIGINT NOT NULL,
  disputed BOOLEAN DEFAULT false NOT NULL,
  PRIMARY KEY (id)
);
CREATE TABLE IF NOT EXISTS queue (
  project VARCHAR NOT NULL,
  seq BIGINT NOT NULL CHECK (seq >= 0),
  action VARCHAR NOT NULL CHECK (action IN ('start', 'wake', 'park', 'send')),
  agent VARCHAR NOT NULL,
  work_item VARCHAR,
  machine VARCHAR,
  not_before TIMESTAMPTZ,
  state VARCHAR NOT NULL CHECK (state IN ('waiting', 'held', 'sent', 'done')),
  attempts BIGINT DEFAULT 0 NOT NULL CHECK (attempts >= 0),
  created_at TIMESTAMPTZ NOT NULL,
  PRIMARY KEY (project, seq)
);
CREATE TABLE IF NOT EXISTS received (
  source_id BIGINT NOT NULL,
  at_offset BIGINT NOT NULL,
  seq BIGINT NOT NULL CHECK (seq >= 0),
  session_id VARCHAR,
  "at" TIMESTAMPTZ NOT NULL CHECK (epoch_ms("at") BETWEEN 1000000000000 AND 100000000000000),
  from_name VARCHAR,
  text_sum VARCHAR,
  msg_id VARCHAR,
  line_bytes BIGINT NOT NULL CHECK (line_bytes > 0),
  PRIMARY KEY (source_id, at_offset, seq)
);
CREATE TABLE IF NOT EXISTS runs (
  id VARCHAR NOT NULL,
  project VARCHAR NOT NULL,
  agent VARCHAR NOT NULL,
  machine VARCHAR NOT NULL,
  work_item VARCHAR,
  config_version_id VARCHAR NOT NULL,
  started_at TIMESTAMPTZ NOT NULL,
  ended_at TIMESTAMPTZ,
  outcome_kind VARCHAR,
  outcome_ref VARCHAR,
  interventions BIGINT DEFAULT 0 NOT NULL,
  level VARCHAR,
  scope JSON,
  start_reason VARCHAR,
  tenant VARCHAR,
  region VARCHAR,
  disputed BOOLEAN DEFAULT false NOT NULL,
  PRIMARY KEY (id)
);
CREATE TABLE IF NOT EXISTS sends (
  project VARCHAR NOT NULL,
  agent VARCHAR NOT NULL,
  receiver VARCHAR NOT NULL,
  sent_at TIMESTAMPTZ NOT NULL,
  PRIMARY KEY (project, agent, receiver, sent_at)
);
CREATE TABLE IF NOT EXISTS session_totals (
  session_id VARCHAR NOT NULL,
  model VARCHAR NOT NULL,
  tokens_in BIGINT NOT NULL,
  tokens_out BIGINT NOT NULL,
  thinking BIGINT NOT NULL,
  cache_read BIGINT NOT NULL,
  cache_write BIGINT NOT NULL,
  web_searches BIGINT NOT NULL,
  cost_usd DECIMAL(18, 9),
  lines_added BIGINT,
  lines_removed BIGINT,
  api_ms BIGINT,
  api_ms_no_retry BIGINT,
  tool_ms BIGINT,
  "at" TIMESTAMPTZ NOT NULL,
  source_id BIGINT NOT NULL,
  at_offset BIGINT NOT NULL,
  PRIMARY KEY (session_id, model)
);
CREATE TABLE IF NOT EXISTS sessions (
  id VARCHAR NOT NULL,
  machine VARCHAR NOT NULL,
  kind VARCHAR NOT NULL CHECK (kind IN ('main', 'subagent')),
  parent_session_id VARCHAR,
  project VARCHAR,
  agent VARCHAR,
  runtime VARCHAR,
  runtime_version VARCHAR,
  started_at TIMESTAMPTZ NOT NULL,
  ended_at TIMESTAMPTZ,
  "end" VARCHAR,
  exit BIGINT,
  transcript_path VARCHAR,
  transcript_digest VARCHAR,
  source_id BIGINT NOT NULL,
  native JSON,
  disputed BOOLEAN DEFAULT false NOT NULL,
  PRIMARY KEY (id)
);
CREATE TABLE IF NOT EXISTS source_precedence (
  field VARCHAR NOT NULL,
  source_kind VARCHAR NOT NULL,
  rank BIGINT NOT NULL,
  PRIMARY KEY (field, source_kind)
);
CREATE SEQUENCE IF NOT EXISTS sources_id_seq;
CREATE TABLE IF NOT EXISTS sources (
  id BIGINT DEFAULT nextval('sources_id_seq') NOT NULL,
  machine VARCHAR NOT NULL,
  kind VARCHAR NOT NULL,
  plugin VARCHAR,
  dev BIGINT,
  ino BIGINT,
  cursor VARCHAR,
  head_len BIGINT CHECK (head_len BETWEEN 0 AND 1024),
  head_sum BLOB,
  path VARCHAR,
  url_hash VARCHAR,
  "offset" BIGINT DEFAULT 0 NOT NULL CHECK ("offset" >= 0),
  size BIGINT DEFAULT 0 NOT NULL,
  first_read_at TIMESTAMPTZ NOT NULL CHECK (epoch_ms(first_read_at) BETWEEN 1000000000000 AND 100000000000000),
  last_read_at TIMESTAMPTZ NOT NULL,
  gone_at TIMESTAMPTZ,
  trust VARCHAR DEFAULT 'primary' NOT NULL CHECK (trust IN ('primary', 'check')),
  refused_offset BIGINT,
  refused_kind VARCHAR,
  refused_at TIMESTAMPTZ,
  PRIMARY KEY (id)
);
CREATE TABLE IF NOT EXISTS starts (
  source_id BIGINT NOT NULL,
  at_offset BIGINT NOT NULL,
  "at" TIMESTAMPTZ NOT NULL CHECK (epoch_ms("at") BETWEEN 1000000000000 AND 100000000000000),
  PRIMARY KEY (source_id, at_offset)
);
CREATE TABLE IF NOT EXISTS steps (
  id VARCHAR NOT NULL,
  session_id VARCHAR NOT NULL,
  run_id VARCHAR,
  seq BIGINT NOT NULL,
  started_at TIMESTAMPTZ NOT NULL,
  ended_at TIMESTAMPTZ,
  origin VARCHAR,
  from_action_id VARCHAR,
  permission_mode VARCHAR,
  config_version_id VARCHAR,
  compacted BOOLEAN DEFAULT false NOT NULL,
  source_id BIGINT NOT NULL,
  at_offset BIGINT NOT NULL,
  native JSON,
  disputed BOOLEAN DEFAULT false NOT NULL,
  PRIMARY KEY (id)
);
CREATE TABLE IF NOT EXISTS timers (
  project VARCHAR NOT NULL,
  name VARCHAR NOT NULL,
  every INTERVAL,
  fires_at TIMESTAMPTZ NOT NULL,
  action VARCHAR NOT NULL,
  agent VARCHAR,
  last_fired_at TIMESTAMPTZ,
  PRIMARY KEY (project, name)
);
CREATE TABLE IF NOT EXISTS tombstones (
  id VARCHAR NOT NULL,
  entity_kind VARCHAR NOT NULL,
  entity_id VARCHAR NOT NULL,
  field VARCHAR,
  why VARCHAR NOT NULL,
  "by" VARCHAR NOT NULL,
  "at" TIMESTAMPTZ NOT NULL,
  kept VARCHAR NOT NULL CHECK (kept IN ('digest', 'pointer', 'nothing')),
  ledger_machine VARCHAR NOT NULL,
  ledger_seq BIGINT NOT NULL,
  PRIMARY KEY (id)
);
CREATE TABLE IF NOT EXISTS tool_calls (
  id VARCHAR NOT NULL,
  api_call_id VARCHAR,
  step_id VARCHAR,
  session_id VARCHAR NOT NULL,
  "at" TIMESTAMPTZ NOT NULL,
  tool VARCHAR NOT NULL,
  mcp_server VARCHAR,
  target VARCHAR,
  target_sum VARCHAR,
  tagged VARCHAR,
  ok BOOLEAN,
  ended_at TIMESTAMPTZ,
  result_bytes BIGINT,
  spawned_session_id VARCHAR,
  decision_id VARCHAR,
  source_id BIGINT NOT NULL,
  at_offset BIGINT NOT NULL,
  native JSON,
  disputed BOOLEAN DEFAULT false NOT NULL,
  PRIMARY KEY (id)
);
CREATE TABLE IF NOT EXISTS tool_kinds (
  tool VARCHAR NOT NULL,
  kind VARCHAR NOT NULL CHECK (kind IN ('read', 'write', 'run', 'search', 'web', 'spawn', 'message', 'mcp', 'other')),
  PRIMARY KEY (tool)
);
CREATE TABLE IF NOT EXISTS upkeep_settings (
  database VARCHAR NOT NULL CHECK (database = 'machine' OR database LIKE 'fleet-_%'),
  keep_days BIGINT NOT NULL CHECK (keep_days >= 0),
  keep_from VARCHAR NOT NULL,
  keep_config VARCHAR,
  sweep_every_ms BIGINT NOT NULL CHECK (sweep_every_ms > 0),
  edge_ok_days BIGINT NOT NULL CHECK (edge_ok_days >= 0),
  edge_failed_days BIGINT NOT NULL CHECK (edge_failed_days >= 0),
  max_bytes BIGINT NOT NULL CHECK (max_bytes >= 0),
  backup_to VARCHAR,
  backup_every_ms BIGINT CHECK (backup_every_ms >= 0),
  backup_keep BIGINT CHECK (backup_keep >= 0),
  set_at TIMESTAMPTZ NOT NULL,
  unread VARCHAR,
  PRIMARY KEY (database)
);
CREATE TABLE IF NOT EXISTS work (
  session_id VARCHAR NOT NULL,
  how VARCHAR NOT NULL CHECK (how IN ('dispatch', 'pr-link', 'branch', 'now-line')),
  from_at TIMESTAMPTZ NOT NULL CHECK (epoch_ms(from_at) BETWEEN 1000000000000 AND 100000000000000),
  to_at TIMESTAMPTZ CHECK (to_at IS NULL OR to_at >= from_at),
  ticket VARCHAR NOT NULL,
  source_id BIGINT NOT NULL,
  at_offset BIGINT NOT NULL,
  PRIMARY KEY (session_id, how, from_at)
);
CREATE TABLE IF NOT EXISTS work_items (
  pattern VARCHAR NOT NULL,
  external_id VARCHAR NOT NULL,
  source_id BIGINT NOT NULL,
  title_hash VARCHAR,
  state VARCHAR,
  scope JSON,
  questions_open BIGINT,
  acceptance_ids VARCHAR[],
  read_at TIMESTAMPTZ NOT NULL,
  external_version VARCHAR,
  disputed BOOLEAN DEFAULT false NOT NULL,
  PRIMARY KEY (pattern, external_id)
);
