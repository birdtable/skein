package record

// What happened around the steps: each hook or custom
// event, each message between sessions or to a person, each compaction
// and each failure that bought nothing. Times are integer Unix
// milliseconds. A column that may be unread is nullable: NULL is unread,
// never 0. compactions and failures are today's tables
// (internal/index/sql.go) plus step_id and run_id; events gains its
// fields, which today's index drops, and its own id as the key, so the same
// event sent twice is one row and an event no file said has no source; and messages its sender, its channel,
// its answer and its hold.

// eventsFlagOff is these tables' default for a 0-or-1 flag.
var eventsFlagOff = "0"

// init registers events, messages, compactions and failures, as
// registry.go asks of each table's file. Their column names repeat
// because tables share them.
//
//nolint:gochecknoinits,goconst // registry.go's rule; column names, not magic values
func init() {
	Register(Table{
		Name: "events", Kind: Fact, Class: ClassDetail, PrimaryKey: []string{"id"},
		Note: "one hook or custom event; today's events, with its fields kept",
		Columns: []Column{
			{Name: "id", Type: Text, Note: "the event's own id, given by its writer"},
			{Name: "source_id", Type: Integer, Nullable: true, Note: "NULL for an event no file said"},
			{Name: "at_offset", Type: Integer, Nullable: true, Note: "NULL for an event no file said"},
			{Name: "at", Type: Time},
			{Name: "session_id", Type: Text, Nullable: true, Note: "NULL for an event no session wrote, a reconcile's"},
			{Name: "step_id", Type: Text, Nullable: true},
			{Name: "run_id", Type: Text, Nullable: true},
			{Name: "project", Type: Text, Nullable: true},
			{Name: "agent", Type: Text, Nullable: true},
			{Name: "kind", Type: Text, Note: "namespaced, no CHECK list: tool.before, scope.checked, acme.reconciled"},
			{Name: "native", Type: Text, Nullable: true, Note: "the runtime's own name for it"},
			{Name: "src", Type: Text, Note: "open: hook, record, transcript, launcher, reconcile, a source plugin"},
			{Name: "hook_name", Type: Text, Nullable: true, Note: "the team hook that wrote it"},
			{Name: "fields", Type: JSON, Nullable: true, Check: "length(fields) <= 8192",
				Note: "at most 8 KiB"},
			{Name: "config_version_id", Type: Text, Nullable: true},
			{Name: "machine", Type: Text, Nullable: true, Note: "the machine that wrote it"},
			{Name: "cwd", Type: Text, Nullable: true},
			{Name: "start_id", Type: Text, Nullable: true},
			{Name: "instance_of", Type: Text, Nullable: true, Note: "the kind the agent is an instance of"},
			{Name: "runtime", Type: Text, Nullable: true},
			{Name: "runtime_version", Type: Text, Nullable: true},
			{Name: "pid", Type: Integer, Nullable: true, Note: "the session's process"},
			{Name: "pid_start", Type: Text, Nullable: true},
			{Name: "data_digest", Type: Text, Nullable: true, Note: "the sha256 of data too large for fields"},
			{Name: "data_bytes", Type: Integer, Nullable: true, Check: "data_bytes >= 0"},
		},
	})
	Register(Table{
		Name: "messages", Kind: Fact, PrimaryKey: []string{"action_id"},
		Note: "one message between sessions or to a person; today's messages",
		Columns: []Column{
			{Name: "action_id", Type: Text, Note: "the sender's send"},
			{Name: "from_session_id", Type: Text, Nullable: true},
			{Name: "to_session_id", Type: Text, Nullable: true, Note: "NULL: not delivered, not ours, or to a channel"},
			{Name: "to_channel", Type: Text, Nullable: true, Note: "a person's channel, or else to_session_id"},
			{Name: "delivered_at", Type: Time, Nullable: true},
			{Name: "answered_at", Type: Time, Nullable: true},
			{Name: "bytes", Type: Integer, Check: "bytes >= 0"},
			{Name: "held", Type: Bool, Default: &eventsFlagOff,
				Note: "delivery held, neutral; the reason in native"},
			{Name: "thread", Type: Text, Nullable: true, Note: "a work item"},
			{Name: "native", Type: JSON, Nullable: true,
				Note: "today's to_name, summary, text_sum, msg_id, ok, line_bytes"},
		},
	})
	Register(Table{
		Name: "compactions", Kind: Fact, PrimaryKey: []string{"source_id", "at_offset"},
		Note: "one compaction, with what it dropped and kept; today's compactions",
		Columns: []Column{
			{Name: "source_id", Type: Integer},
			{Name: "at_offset", Type: Integer},
			{Name: "session_id", Type: Text},
			{Name: "at", Type: Time},
			{Name: "trigger", Type: Text, Nullable: true, Note: "auto, manual, verbatim"},
			{Name: "pre_tokens", Type: Integer, Nullable: true},
			{Name: "post_tokens", Type: Integer, Nullable: true},
			{Name: "dropped", Type: Integer, Nullable: true},
			{Name: "step_id", Type: Text, Nullable: true},
			{Name: "run_id", Type: Text, Nullable: true},
		},
	})
	Register(Table{
		Name: "failures", Kind: Fact, PrimaryKey: []string{"source_id", "at_offset"},
		Note: "spend that bought nothing: an API error, a rate limit, a refusal; today's failures",
		Columns: []Column{
			{Name: "source_id", Type: Integer},
			{Name: "at_offset", Type: Integer},
			{Name: "session_id", Type: Text},
			{Name: "at", Type: Time},
			{Name: "kind", Type: Text, Check: "kind IN ('api_error', 'rate_limit', 'overloaded', 'refused')",
				Note: "skein's own words"},
			{Name: "detail", Type: Text, Nullable: true, Note: "the error's code, never its text"},
			{Name: "step_id", Type: Text, Nullable: true},
			{Name: "run_id", Type: Text, Nullable: true},
		},
	})
}
