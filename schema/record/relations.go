package record

// The record's relations as data: each line of the ER
// diagram, with the columns that carry it, and the primary key of every
// table. relations_test.go holds the list to the diagram's own lines in
// testdata/er.mmd and every column to the registry, so the DDL's foreign
// keys have an independent list to be checked against.

// A Key is columns of one table, in order.
type Key struct {
	Table   string
	Columns []string
}

// A Relation is one line of the ER diagram. Left, Card, Right and Label
// are the line as the diagram writes it, its entities by their diagram
// names. From holds the referring columns and To the columns they name,
// pair by pair. Optional is true where a referring column may be NULL:
// the row then names nothing on the other side.
type Relation struct {
	Left, Card, Right, Label string
	From, To                 Key
	Optional                 bool
	Note                     string
}

// Entities are the ER diagram's entity names and the table each is.
//
//nolint:gochecknoglobals,goconst // the schema's data, read only; table and column names, not magic values
var Entities = map[string]string{
	"AGENT_STATE":    "agent_state",
	"AGENT_VERSION":  "agent_versions",
	"ANCHOR":         "anchors",
	"API_CALL":       "api_calls",
	"ARTIFACT":       "artifacts",
	"CHECKPOINT":     "checkpoints",
	"CLAIM":          "claims",
	"COMPACTION":     "compactions",
	"CONFIG_PART":    "config_parts",
	"CONFIG_VERSION": "config_versions",
	"COST_LINE":      "cost_lines",
	"DECISION":       "decisions",
	"DELIVERY":       "deliveries",
	"EVENT":          "events",
	"FAILURE":        "failures",
	"FLEET_HOST":     "fleet_hosts",
	"FLEET_ORCH":     "fleet_orchestrator",
	"GIVEN_APPROVAL": "given_approvals",
	"GIVEN_CONFIG":   "given_config",
	"GIVEN_LEASE":    "given_leases",
	"GIVEN_LIMIT":    "given_limits",
	"GIVEN_SCOPE":    "given_scopes",
	"LEASE":          "leases",
	"LEDGER":         "ledger",
	"LINK":           "links",
	"MACHINE":        "machines",
	"MACHINE_ROOM":   "machine_room",
	"ACCOUNT_WINDOW": "account_windows",
	"ENGINE_RUN":     "engine_runs",
	"JOB_RUN":        "job_runs",
	"MESSAGE":        "messages",
	"OUTBOX":         "outbox",
	"PRICE":          "prices",
	"PROOF":          "proofs",
	"QUEUE":          "queue",
	"RUN":            "runs",
	"SESSION":        "sessions",
	"SOURCE":         "sources",
	"STEP":           "steps",
	"TIMER":          "timers",
	"TOMBSTONE":      "tombstones",
	"TOOL_CALL":      "tool_calls",
	"WORK_ITEM":      "work_items",
}

// k is a Key, written short.
func k(table string, cols ...string) Key { return Key{Table: table, Columns: cols} }

// Relations are the ER diagram's lines, one each, in its order.
//
//nolint:gochecknoglobals,goconst // the schema's data, read only; table and column names, not magic values
var Relations = []Relation{
	{Left: "MACHINE", Card: "||--o{", Right: "AGENT_VERSION", Label: "hosts", From: k("agent_versions", "machine"), To: k("machines", "machine")},
	{Left: "MACHINE", Card: "||--o{", Right: "SOURCE", Label: "reads", From: k("sources", "machine"), To: k("machines", "machine")},
	{Left: "MACHINE", Card: "||--o{", Right: "LEDGER", Label: "writes", From: k("ledger", "machine"), To: k("machines", "machine")},
	{Left: "MACHINE", Card: "||--o{", Right: "ANCHOR", Label: "publishes", From: k("anchors", "machine"), To: k("machines", "machine")},

	{Left: "CONFIG_VERSION", Card: "||--|{", Right: "CONFIG_PART", Label: "is made of", From: k("config_parts", "config_version_id"), To: k("config_versions", "id")},
	{Left: "CONFIG_VERSION", Card: "||--o{", Right: "AGENT_VERSION", Label: "governs", Optional: true, From: k("agent_versions", "config_version_id"), To: k("config_versions", "id")},
	{Left: "CONFIG_VERSION", Card: "||--o{", Right: "RUN", Label: "ran under", From: k("runs", "config_version_id"), To: k("config_versions", "id")},
	{Left: "CONFIG_VERSION", Card: "||--o{", Right: "STEP", Label: "ran under", Optional: true, From: k("steps", "config_version_id"), To: k("config_versions", "id")},
	{Left: "CONFIG_VERSION", Card: "||--o{", Right: "LEDGER", Label: "stamped on", Optional: true, From: k("ledger", "config_version_id"), To: k("config_versions", "id")},

	{Left: "WORK_ITEM", Card: "||--o{", Right: "RUN", Label: "worked on by", Optional: true, From: k("runs", "work_item"), To: k("work_items", "external_id"),
		Note: "a run names its item by the item's id; the pattern is the team's"},
	{Left: "WORK_ITEM", Card: "||--o{", Right: "LINK", Label: "joined by", From: k("links", "entity_id"), To: k("work_items", "external_id"),
		Note: "where entity_kind names a work item"},

	{Left: "RUN", Card: "||--o{", Right: "STEP", Label: "contains", Optional: true, From: k("steps", "run_id"), To: k("runs", "id")},
	{Left: "RUN", Card: "||--o{", Right: "ARTIFACT", Label: "produced", Optional: true, From: k("artifacts", "run_id"), To: k("runs", "id")},
	{Left: "RUN", Card: "||--o{", Right: "PROOF", Label: "checked by", Optional: true, From: k("proofs", "run_id"), To: k("runs", "id")},
	{Left: "RUN", Card: "||--o{", Right: "DECISION", Label: "shaped by", Optional: true, From: k("decisions", "run_id"), To: k("runs", "id")},
	{Left: "RUN", Card: "||--o{", Right: "EVENT", Label: "recorded in", Optional: true, From: k("events", "run_id"), To: k("runs", "id")},
	{Left: "RUN", Card: "||--o{", Right: "LEASE", Label: "holds", Optional: true, From: k("leases", "run_id"), To: k("runs", "id")},

	{Left: "SESSION", Card: "||--o{", Right: "STEP", Label: "turns of", From: k("steps", "session_id"), To: k("sessions", "id")},
	{Left: "SESSION", Card: "||--o{", Right: "SESSION", Label: "spawned subagent", Optional: true, From: k("sessions", "parent_session_id"), To: k("sessions", "id")},
	{Left: "SESSION", Card: "||--o{", Right: "MESSAGE", Label: "sends", Optional: true, From: k("messages", "from_session_id"), To: k("sessions", "id")},
	{Left: "SESSION", Card: "||--o{", Right: "COMPACTION", Label: "has", From: k("compactions", "session_id"), To: k("sessions", "id")},
	{Left: "SESSION", Card: "||--o{", Right: "FAILURE", Label: "has", From: k("failures", "session_id"), To: k("sessions", "id")},

	{Left: "STEP", Card: "||--o{", Right: "API_CALL", Label: "makes", Optional: true, From: k("api_calls", "step_id"), To: k("steps", "id")},
	{Left: "STEP", Card: "||--|{", Right: "COST_LINE", Label: "costs, per cause", From: k("cost_lines", "step_id"), To: k("steps", "id")},
	{Left: "STEP", Card: "||--o{", Right: "EVENT", Label: "emits", Optional: true, From: k("events", "step_id"), To: k("steps", "id")},
	{Left: "API_CALL", Card: "||--o{", Right: "TOOL_CALL", Label: "requests", Optional: true, From: k("tool_calls", "api_call_id"), To: k("api_calls", "id")},
	{Left: "TOOL_CALL", Card: "||--o|", Right: "DECISION", Label: "gated by", Optional: true, From: k("decisions", "tool_call_id"), To: k("tool_calls", "id")},
	{Left: "TOOL_CALL", Card: "||--o|", Right: "MESSAGE", Label: "is a send", From: k("messages", "action_id"), To: k("tool_calls", "id"),
		Note: "a message is keyed by the tool call that sent it"},

	{Left: "ARTIFACT", Card: "||--o{", Right: "PROOF", Label: "proved by", Optional: true, From: k("proofs", "artifact_id"), To: k("artifacts", "id")},
	{Left: "ARTIFACT", Card: "||--o{", Right: "LINK", Label: "joined by", From: k("links", "entity_id"), To: k("artifacts", "id"),
		Note: "where entity_kind names an artifact"},
	{Left: "ARTIFACT", Card: "||--o{", Right: "DECISION", Label: "approved by (bound to digest)", Optional: true, From: k("decisions", "bound_to"), To: k("artifacts", "digest"),
		Note: "an approval is bound to the artifact's digest, never its id"},

	{Left: "SOURCE", Card: "||--o{", Right: "SESSION", Label: "said", From: k("sessions", "source_id"), To: k("sources", "id")},
	{Left: "SOURCE", Card: "||--o{", Right: "API_CALL", Label: "said", From: k("api_calls", "source_id"), To: k("sources", "id")},
	{Left: "SOURCE", Card: "||--o{", Right: "TOOL_CALL", Label: "said", From: k("tool_calls", "source_id"), To: k("sources", "id")},
	{Left: "SOURCE", Card: "||--o{", Right: "EVENT", Label: "said", Optional: true, From: k("events", "source_id"), To: k("sources", "id")},
	{Left: "SOURCE", Card: "||--o{", Right: "ARTIFACT", Label: "said", From: k("artifacts", "source_id"), To: k("sources", "id")},
	{Left: "SOURCE", Card: "||--o{", Right: "PROOF", Label: "said", From: k("proofs", "source_id"), To: k("sources", "id")},
	{Left: "SOURCE", Card: "||--o{", Right: "WORK_ITEM", Label: "said", From: k("work_items", "source_id"), To: k("sources", "id")},
	{Left: "SOURCE", Card: "||--o{", Right: "CLAIM", Label: "asserts", From: k("claims", "source_id"), To: k("sources", "id")},
	{Left: "SOURCE", Card: "||--||", Right: "CHECKPOINT", Label: "resumes at", From: k("checkpoints", "source_id"), To: k("sources", "id")},

	{Left: "LEDGER", Card: "||--o{", Right: "DECISION", Label: "is the record of", Optional: true,
		From: k("decisions", "ledger_machine", "ledger_seq"), To: k("ledger", "machine", "seq"),
		Note: "NULL for a decision read from a guard event"},
	{Left: "LEDGER", Card: "||--o{", Right: "TOMBSTONE", Label: "records erasure",
		From: k("tombstones", "ledger_machine", "ledger_seq"), To: k("ledger", "machine", "seq")},

	{Left: "MACHINE", Card: "|o--o{", Right: "FLEET_ORCH", Label: "orchestrates", Optional: true, From: k("fleet_orchestrator", "machine"), To: k("machines", "machine")},
	{Left: "MACHINE", Card: "|o--o{", Right: "FLEET_ORCH", Label: "handed over", Optional: true, From: k("fleet_orchestrator", "handed_from"), To: k("machines", "machine")},
	{Left: "MACHINE", Card: "|o--o{", Right: "QUEUE", Label: "chosen for", Optional: true, From: k("queue", "machine"), To: k("machines", "machine")},
	{Left: "WORK_ITEM", Card: "|o--o{", Right: "QUEUE", Label: "queued for", Optional: true, From: k("queue", "work_item"), To: k("work_items", "external_id"),
		Note: "a queued thing names its item by the item's id, as a run does"},
	{Left: "MACHINE", Card: "||--o{", Right: "AGENT_STATE", Label: "hosts now", From: k("agent_state", "machine"), To: k("machines", "machine")},
	{Left: "SESSION", Card: "|o--o|", Right: "AGENT_STATE", Label: "is the session of", Optional: true, From: k("agent_state", "session_id"), To: k("sessions", "id")},
	{Left: "MACHINE", Card: "||--o{", Right: "MACHINE_ROOM", Label: "shares", From: k("machine_room", "machine"), To: k("machines", "machine")},
	{Left: "MACHINE", Card: "||--o{", Right: "ACCOUNT_WINDOW", Label: "has accounts at", From: k("account_windows", "machine"), To: k("machines", "machine")},
	{Left: "MACHINE", Card: "||--o{", Right: "ENGINE_RUN", Label: "ran", From: k("engine_runs", "machine"), To: k("machines", "machine")},
	{Left: "MACHINE", Card: "||--o{", Right: "JOB_RUN", Label: "ran jobs", From: k("job_runs", "machine"), To: k("machines", "machine")},
	{Left: "MACHINE", Card: "||--o{", Right: "FLEET_HOST", Label: "holds a fleet's agents", From: k("fleet_hosts", "machine"), To: k("machines", "machine")},
	{Left: "MESSAGE", Card: "||--o{", Right: "DELIVERY", Label: "is routed by", From: k("deliveries", "action_id"), To: k("messages", "action_id")},
	{Left: "MACHINE", Card: "|o--o{", Right: "DELIVERY", Label: "receives", Optional: true, From: k("deliveries", "to_machine"), To: k("machines", "machine")},
	{Left: "MACHINE", Card: "||--o{", Right: "OUTBOX", Label: "is held for", From: k("outbox", "machine"), To: k("machines", "machine")},
	{Left: "LEDGER", Card: "}o--||", Right: "LEDGER", Label: "prev_hash", Optional: true, From: k("ledger", "prev_hash"), To: k("ledger", "hash")},
	{Left: "PRICE", Card: "}o--o{", Right: "API_CALL", Label: "prices by model and day", Optional: true, From: k("api_calls", "model", "at"), To: k("prices", "model", "from_day"),
		Note: "the price whose from_day is the latest on or before the call's day"},
}

// PrimaryKeys are every table's primary key, by table.
//
//nolint:gochecknoglobals,goconst // the schema's data, read only; table and column names, not magic values
var PrimaryKeys = map[string][]string{
	"agent_shown":        {"project", "agent"},
	"agent_state":        {"project", "agent"},
	"agent_versions":     {"machine", "project", "agent", "from_at"},
	"anchors":            {"machine", "anchored_at"},
	"api_calls":          {"id"},
	"artifacts":          {"id"},
	"backgrounds":        {"action_id"},
	"checkpoints":        {"source_id"},
	"ci_waits":           {"project", "agent", "repo", "run", "ref"},
	"claims":             {"entity_kind", "entity_id", "field", "source_id", "at_offset"},
	"compactions":        {"source_id", "at_offset"},
	"content":            {"digest"},
	"config_parts":       {"config_version_id", "part_kind", "name"},
	"config_versions":    {"id"},
	"cost_lines":         {"step_id", "cause_kind", "cause_ref"},
	"decisions":          {"id"},
	"deliveries":         {"project", "action_id", "to_agent"},
	"events":             {"id"},
	"facts":              {"entity", "field", "source", "read_at"},
	"failures":           {"source_id", "at_offset"},
	"fleet_hosts":        {"project", "machine"},
	"fleet_orchestrator": {"project"},
	"given_approvals":    {"project", "decision_id"},
	"given_config":       {"project", "agent"},
	"given_leases":       {"project", "scope_kind", "scope"},
	"given_limits":       {"project", "name"},
	"given_scopes":       {"project", "pattern", "external_id"},
	"holds":              {"project", "agent"},
	"host_timers":        {"project", "machine", "agent", "kind", "ref"},
	"host_queue":         {"project", "machine", "agent"},
	"inbox":              {"project", "machine", "agent", "id"},
	"instances":          {"project", "name"},
	"bindings":           {"project", "agent"},
	"agent_configs":      {"project", "agent", "kind", "key"},
	"config_starts":      {"project", "agent"},
	"launches":           {"project", "agent"},
	"incidents":          {"id"},
	"leases":             {"project", "scope_kind", "scope", "from_at"},
	"ledger":             {"machine", "seq"},
	"links":              {"entity_kind", "entity_id", "system", "external_id"},
	"machine_room":       {"machine", "resource", "holder"},
	"account_windows":    {"machine", "account", "limit_window"},
	"engine_fleets":      {"name"},
	"projects":           {"name"},
	"upkeep_settings":    {"database"},
	"engine_runs":        {"machine", "started_at"},
	"database_sizes":     {"machine", "database", "day"},
	"job_runs":           {"machine", "job", "slot", "started_at"},
	"machines":           {"machine"},
	"messages":           {"action_id"},
	"meta":               {"key"},
	"job_takes":          {"source_id", "at_offset"},
	"notices":            {"project", "ask", "step", "channel", "recipient"},
	"probe_runs":         {"project", "name"},
	"app_looks":          {"project"},
	"now_lines":          {"source_id", "at_offset"},
	"now_work":           {"session_id", "source_id", "at_offset"},
	"outbox":             {"project", "id"},
	"outcomes":           {"ticket", "at", "kind", "ref"},
	"prices":             {"model", "from_day"},
	"proofs":             {"id"},
	"queue":              {"project", "seq"},
	"received":           {"source_id", "at_offset", "seq"},
	"runs":               {"id"},
	"session_totals":     {"session_id", "model"},
	"sends":              {"project", "agent", "receiver", "sent_at"},
	"sessions":           {"id"},
	"source_precedence":  {"field", "source_kind"},
	"sources":            {"id"},
	"starts":             {"source_id", "at_offset"},
	"steps":              {"id"},
	"timers":             {"project", "name"},
	"tombstones":         {"id"},
	"tool_calls":         {"id"},
	"tool_kinds":         {"tool"},
	"work":               {"session_id", "how", "from_at"},
	"work_items":         {"pattern", "external_id"},
}
