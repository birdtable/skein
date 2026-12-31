-- account_windows(machine) -> machines(machine)
SELECT count(*) FROM "account_windows" AS c WHERE c."machine" IS NOT NULL AND NOT EXISTS (SELECT 1 FROM "machines" AS p WHERE p."machine" = c."machine");
-- agent_state(machine) -> machines(machine)
SELECT count(*) FROM "agent_state" AS c WHERE c."machine" IS NOT NULL AND NOT EXISTS (SELECT 1 FROM "machines" AS p WHERE p."machine" = c."machine");
-- agent_state(session_id) -> sessions(id)
SELECT count(*) FROM "agent_state" AS c WHERE c."session_id" IS NOT NULL AND NOT EXISTS (SELECT 1 FROM "sessions" AS p WHERE p."id" = c."session_id");
-- agent_versions(machine) -> machines(machine)
SELECT count(*) FROM "agent_versions" AS c WHERE c."machine" IS NOT NULL AND NOT EXISTS (SELECT 1 FROM "machines" AS p WHERE p."machine" = c."machine");
-- agent_versions(config_version_id) -> config_versions(id)
SELECT count(*) FROM "agent_versions" AS c WHERE c."config_version_id" IS NOT NULL AND NOT EXISTS (SELECT 1 FROM "config_versions" AS p WHERE p."id" = c."config_version_id");
-- anchors(machine) -> machines(machine)
SELECT count(*) FROM "anchors" AS c WHERE c."machine" IS NOT NULL AND NOT EXISTS (SELECT 1 FROM "machines" AS p WHERE p."machine" = c."machine");
-- api_calls(step_id) -> steps(id)
SELECT count(*) FROM "api_calls" AS c WHERE c."step_id" IS NOT NULL AND NOT EXISTS (SELECT 1 FROM "steps" AS p WHERE p."id" = c."step_id");
-- api_calls(source_id) -> sources(id)
SELECT count(*) FROM "api_calls" AS c WHERE c."source_id" IS NOT NULL AND NOT EXISTS (SELECT 1 FROM "sources" AS p WHERE p."id" = c."source_id");
-- artifacts(run_id) -> runs(id)
SELECT count(*) FROM "artifacts" AS c WHERE c."run_id" IS NOT NULL AND NOT EXISTS (SELECT 1 FROM "runs" AS p WHERE p."id" = c."run_id");
-- artifacts(source_id) -> sources(id)
SELECT count(*) FROM "artifacts" AS c WHERE c."source_id" IS NOT NULL AND NOT EXISTS (SELECT 1 FROM "sources" AS p WHERE p."id" = c."source_id");
-- checkpoints(source_id) -> sources(id)
SELECT count(*) FROM "checkpoints" AS c WHERE c."source_id" IS NOT NULL AND NOT EXISTS (SELECT 1 FROM "sources" AS p WHERE p."id" = c."source_id");
-- claims(source_id) -> sources(id)
SELECT count(*) FROM "claims" AS c WHERE c."source_id" IS NOT NULL AND NOT EXISTS (SELECT 1 FROM "sources" AS p WHERE p."id" = c."source_id");
-- compactions(session_id) -> sessions(id)
SELECT count(*) FROM "compactions" AS c WHERE c."session_id" IS NOT NULL AND NOT EXISTS (SELECT 1 FROM "sessions" AS p WHERE p."id" = c."session_id");
-- config_parts(config_version_id) -> config_versions(id)
SELECT count(*) FROM "config_parts" AS c WHERE c."config_version_id" IS NOT NULL AND NOT EXISTS (SELECT 1 FROM "config_versions" AS p WHERE p."id" = c."config_version_id");
-- cost_lines(step_id) -> steps(id)
SELECT count(*) FROM "cost_lines" AS c WHERE c."step_id" IS NOT NULL AND NOT EXISTS (SELECT 1 FROM "steps" AS p WHERE p."id" = c."step_id");
-- decisions(run_id) -> runs(id)
SELECT count(*) FROM "decisions" AS c WHERE c."run_id" IS NOT NULL AND NOT EXISTS (SELECT 1 FROM "runs" AS p WHERE p."id" = c."run_id");
-- decisions(tool_call_id) -> tool_calls(id)
SELECT count(*) FROM "decisions" AS c WHERE c."tool_call_id" IS NOT NULL AND NOT EXISTS (SELECT 1 FROM "tool_calls" AS p WHERE p."id" = c."tool_call_id");
-- decisions(ledger_machine, ledger_seq) -> ledger(machine, seq)
SELECT count(*) FROM "decisions" AS c WHERE c."ledger_machine" IS NOT NULL AND c."ledger_seq" IS NOT NULL AND NOT EXISTS (SELECT 1 FROM "ledger" AS p WHERE p."machine" = c."ledger_machine" AND p."seq" = c."ledger_seq");
-- deliveries(action_id) -> messages(action_id)
SELECT count(*) FROM "deliveries" AS c WHERE c."action_id" IS NOT NULL AND NOT EXISTS (SELECT 1 FROM "messages" AS p WHERE p."action_id" = c."action_id");
-- deliveries(to_machine) -> machines(machine)
SELECT count(*) FROM "deliveries" AS c WHERE c."to_machine" IS NOT NULL AND NOT EXISTS (SELECT 1 FROM "machines" AS p WHERE p."machine" = c."to_machine");
-- engine_runs(machine) -> machines(machine)
SELECT count(*) FROM "engine_runs" AS c WHERE c."machine" IS NOT NULL AND NOT EXISTS (SELECT 1 FROM "machines" AS p WHERE p."machine" = c."machine");
-- events(run_id) -> runs(id)
SELECT count(*) FROM "events" AS c WHERE c."run_id" IS NOT NULL AND NOT EXISTS (SELECT 1 FROM "runs" AS p WHERE p."id" = c."run_id");
-- events(step_id) -> steps(id)
SELECT count(*) FROM "events" AS c WHERE c."step_id" IS NOT NULL AND NOT EXISTS (SELECT 1 FROM "steps" AS p WHERE p."id" = c."step_id");
-- events(source_id) -> sources(id)
SELECT count(*) FROM "events" AS c WHERE c."source_id" IS NOT NULL AND NOT EXISTS (SELECT 1 FROM "sources" AS p WHERE p."id" = c."source_id");
-- failures(session_id) -> sessions(id)
SELECT count(*) FROM "failures" AS c WHERE c."session_id" IS NOT NULL AND NOT EXISTS (SELECT 1 FROM "sessions" AS p WHERE p."id" = c."session_id");
-- fleet_hosts(machine) -> machines(machine)
SELECT count(*) FROM "fleet_hosts" AS c WHERE c."machine" IS NOT NULL AND NOT EXISTS (SELECT 1 FROM "machines" AS p WHERE p."machine" = c."machine");
-- fleet_orchestrator(machine) -> machines(machine)
SELECT count(*) FROM "fleet_orchestrator" AS c WHERE c."machine" IS NOT NULL AND NOT EXISTS (SELECT 1 FROM "machines" AS p WHERE p."machine" = c."machine");
-- fleet_orchestrator(handed_from) -> machines(machine)
SELECT count(*) FROM "fleet_orchestrator" AS c WHERE c."handed_from" IS NOT NULL AND NOT EXISTS (SELECT 1 FROM "machines" AS p WHERE p."machine" = c."handed_from");
-- job_runs(machine) -> machines(machine)
SELECT count(*) FROM "job_runs" AS c WHERE c."machine" IS NOT NULL AND NOT EXISTS (SELECT 1 FROM "machines" AS p WHERE p."machine" = c."machine");
-- leases(run_id) -> runs(id)
SELECT count(*) FROM "leases" AS c WHERE c."run_id" IS NOT NULL AND NOT EXISTS (SELECT 1 FROM "runs" AS p WHERE p."id" = c."run_id");
-- ledger(machine) -> machines(machine)
SELECT count(*) FROM "ledger" AS c WHERE c."machine" IS NOT NULL AND NOT EXISTS (SELECT 1 FROM "machines" AS p WHERE p."machine" = c."machine");
-- ledger(config_version_id) -> config_versions(id)
SELECT count(*) FROM "ledger" AS c WHERE c."config_version_id" IS NOT NULL AND NOT EXISTS (SELECT 1 FROM "config_versions" AS p WHERE p."id" = c."config_version_id");
-- machine_room(machine) -> machines(machine)
SELECT count(*) FROM "machine_room" AS c WHERE c."machine" IS NOT NULL AND NOT EXISTS (SELECT 1 FROM "machines" AS p WHERE p."machine" = c."machine");
-- messages(from_session_id) -> sessions(id)
SELECT count(*) FROM "messages" AS c WHERE c."from_session_id" IS NOT NULL AND NOT EXISTS (SELECT 1 FROM "sessions" AS p WHERE p."id" = c."from_session_id");
-- messages(action_id) -> tool_calls(id)
SELECT count(*) FROM "messages" AS c WHERE c."action_id" IS NOT NULL AND NOT EXISTS (SELECT 1 FROM "tool_calls" AS p WHERE p."id" = c."action_id");
-- outbox(machine) -> machines(machine)
SELECT count(*) FROM "outbox" AS c WHERE c."machine" IS NOT NULL AND NOT EXISTS (SELECT 1 FROM "machines" AS p WHERE p."machine" = c."machine");
-- proofs(run_id) -> runs(id)
SELECT count(*) FROM "proofs" AS c WHERE c."run_id" IS NOT NULL AND NOT EXISTS (SELECT 1 FROM "runs" AS p WHERE p."id" = c."run_id");
-- proofs(artifact_id) -> artifacts(id)
SELECT count(*) FROM "proofs" AS c WHERE c."artifact_id" IS NOT NULL AND NOT EXISTS (SELECT 1 FROM "artifacts" AS p WHERE p."id" = c."artifact_id");
-- proofs(source_id) -> sources(id)
SELECT count(*) FROM "proofs" AS c WHERE c."source_id" IS NOT NULL AND NOT EXISTS (SELECT 1 FROM "sources" AS p WHERE p."id" = c."source_id");
-- queue(machine) -> machines(machine)
SELECT count(*) FROM "queue" AS c WHERE c."machine" IS NOT NULL AND NOT EXISTS (SELECT 1 FROM "machines" AS p WHERE p."machine" = c."machine");
-- runs(config_version_id) -> config_versions(id)
SELECT count(*) FROM "runs" AS c WHERE c."config_version_id" IS NOT NULL AND NOT EXISTS (SELECT 1 FROM "config_versions" AS p WHERE p."id" = c."config_version_id");
-- sessions(parent_session_id) -> sessions(id)
SELECT count(*) FROM "sessions" AS c WHERE c."parent_session_id" IS NOT NULL AND NOT EXISTS (SELECT 1 FROM "sessions" AS p WHERE p."id" = c."parent_session_id");
-- sessions(source_id) -> sources(id)
SELECT count(*) FROM "sessions" AS c WHERE c."source_id" IS NOT NULL AND NOT EXISTS (SELECT 1 FROM "sources" AS p WHERE p."id" = c."source_id");
-- sources(machine) -> machines(machine)
SELECT count(*) FROM "sources" AS c WHERE c."machine" IS NOT NULL AND NOT EXISTS (SELECT 1 FROM "machines" AS p WHERE p."machine" = c."machine");
-- steps(config_version_id) -> config_versions(id)
SELECT count(*) FROM "steps" AS c WHERE c."config_version_id" IS NOT NULL AND NOT EXISTS (SELECT 1 FROM "config_versions" AS p WHERE p."id" = c."config_version_id");
-- steps(run_id) -> runs(id)
SELECT count(*) FROM "steps" AS c WHERE c."run_id" IS NOT NULL AND NOT EXISTS (SELECT 1 FROM "runs" AS p WHERE p."id" = c."run_id");
-- steps(session_id) -> sessions(id)
SELECT count(*) FROM "steps" AS c WHERE c."session_id" IS NOT NULL AND NOT EXISTS (SELECT 1 FROM "sessions" AS p WHERE p."id" = c."session_id");
-- tombstones(ledger_machine, ledger_seq) -> ledger(machine, seq)
SELECT count(*) FROM "tombstones" AS c WHERE c."ledger_machine" IS NOT NULL AND c."ledger_seq" IS NOT NULL AND NOT EXISTS (SELECT 1 FROM "ledger" AS p WHERE p."machine" = c."ledger_machine" AND p."seq" = c."ledger_seq");
-- tool_calls(api_call_id) -> api_calls(id)
SELECT count(*) FROM "tool_calls" AS c WHERE c."api_call_id" IS NOT NULL AND NOT EXISTS (SELECT 1 FROM "api_calls" AS p WHERE p."id" = c."api_call_id");
-- tool_calls(source_id) -> sources(id)
SELECT count(*) FROM "tool_calls" AS c WHERE c."source_id" IS NOT NULL AND NOT EXISTS (SELECT 1 FROM "sources" AS p WHERE p."id" = c."source_id");
-- work_items(source_id) -> sources(id)
SELECT count(*) FROM "work_items" AS c WHERE c."source_id" IS NOT NULL AND NOT EXISTS (SELECT 1 FROM "sources" AS p WHERE p."id" = c."source_id");
