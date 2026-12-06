package record

// What happened: each model call and each tool use. Times
// are integer Unix milliseconds. A column that may be unread is nullable:
// NULL is unread, never 0 (R5), as a call's tokens are when its usage was
// not read. A runtime's own detail is in native, never a column (ruling
// 53). disputed is 1 when a second source gave another value; 12.2 omits it.

// callsFlagOff is the default of a 0-or-1 column of these tables.
var callsFlagOff = "0"

// init registers api_calls and tool_calls, as registry.go asks of each
// table's file (#1502). Their column names repeat because tables share
// them.
//
//nolint:gochecknoinits,goconst // registry.go's rule; column names, not magic values
func init() {
	Register(Table{
		Name: "api_calls", Kind: Fact, PrimaryKey: []string{"id"},
		Note: "one model call; today's calls",
		Columns: []Column{
			{Name: "id", Type: Text, Note: "the runtime's message id"},
			{Name: "step_id", Type: Text, Nullable: true},
			{Name: "session_id", Type: Text},
			{Name: "seq", Type: Integer},
			{Name: "at", Type: Integer},
			{Name: "model", Type: Text, Nullable: true},
			{Name: "requested_model", Type: Text, Nullable: true},
			{Name: "effort", Type: Text, Nullable: true},
			{Name: "stop_reason", Type: Text, Nullable: true},
			{Name: "duration_ms", Type: Integer, Nullable: true},
			{Name: "tokens_in", Type: Integer, Nullable: true},
			{Name: "tokens_out", Type: Integer, Nullable: true},
			{Name: "reasoning_out", Type: Integer, Nullable: true, Note: "today's thinking_out"},
			{Name: "cache_read", Type: Integer, Nullable: true},
			{Name: "cache_write", Type: Integer, Nullable: true, Note: "today's cache_5m plus cache_1h"},
			{Name: "native", Type: JSON, Nullable: true, Note: "the cache tiers, service tier, speed, web searches, sidechain, branch"},
			{Name: "vendor_units", Type: JSON, Nullable: true, Note: "credits, messages (PR-29)"},
			{Name: "billing_basis", Type: Text, Nullable: true, Note: "subscription:<label>, apikey:<env var>, cloud:<profile>, local:<endpoint>; empty"},
			{Name: "machine", Type: Text},
			{Name: "endpoint", Type: Text, Nullable: true, Note: "the serving region or host (PR-25); empty"},
			{Name: "source_id", Type: Integer},
			{Name: "at_offset", Type: Integer},
			{Name: "disputed", Type: Integer, Default: &callsFlagOff, Check: "disputed IN (0, 1)"},
		},
	})
	Register(Table{
		Name: "tool_calls", Kind: Fact, PrimaryKey: []string{"id"},
		Note: "one tool use; today's actions",
		Columns: []Column{
			{Name: "id", Type: Text, Note: "the runtime's tool use id"},
			{Name: "api_call_id", Type: Text, Nullable: true},
			{Name: "step_id", Type: Text, Nullable: true},
			{Name: "session_id", Type: Text},
			{Name: "at", Type: Integer},
			{Name: "tool", Type: Text, Note: "verbatim"},
			{Name: "mcp_server", Type: Text, Nullable: true},
			{Name: "target", Type: Text, Nullable: true, Note: "redacted, at most 120 bytes"},
			{Name: "target_sum", Type: Text, Nullable: true},
			{Name: "tagged", Type: Text, Nullable: true, Note: "the irreversible tag it matched; empty"},
			{Name: "ok", Type: Integer, Nullable: true, Check: "ok IN (0, 1)", Note: "NULL while the tool has no result"},
			{Name: "ended_at", Type: Integer, Nullable: true},
			{Name: "result_bytes", Type: Integer, Nullable: true},
			{Name: "spawned_session_id", Type: Text, Nullable: true},
			{Name: "decision_id", Type: Text, Nullable: true, Note: "the gate's decision on it; empty"},
			{Name: "source_id", Type: Integer},
			{Name: "at_offset", Type: Integer},
			{Name: "native", Type: JSON, Nullable: true, Note: "async, task_id, result_offset"},
			{Name: "disputed", Type: Integer, Default: &callsFlagOff, Check: "disputed IN (0, 1)"},
		},
	})
}
