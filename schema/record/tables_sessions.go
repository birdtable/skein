package record

// What happened: a runtime's sessions and the turns inside
// them. Times are integer Unix milliseconds. A column that may be unread is
// nullable: NULL is unread, never 0 (R5). disputed is 1 when a second
// source gave another value; 12.2 omits it.

// sessionsFlagOff is the default of a 0-or-1 column of these tables.
var sessionsFlagOff = "0"

// init registers sessions and steps, as registry.go asks of each table's
// file (#1502). Their column names repeat because tables share them.
//
//nolint:gochecknoinits,goconst // registry.go's rule; column names, not magic values
func init() {
	Register(Table{
		Name: "sessions", Kind: Fact, PrimaryKey: []string{"id"},
		Note: "one runtime session, main or subagent",
		Columns: []Column{
			{Name: "id", Type: Text, Note: "the runtime's id; a subagent's agentId"},
			{Name: "machine", Type: Text},
			{Name: "kind", Type: Text, Check: "kind IN ('main', 'subagent')"},
			{Name: "parent_session_id", Type: Text, Nullable: true},
			{Name: "project", Type: Text, Nullable: true},
			{Name: "agent", Type: Text, Nullable: true, Note: "NULL for a session no agent claims"},
			{Name: "runtime", Type: Text, Nullable: true},
			{Name: "runtime_version", Type: Text, Nullable: true},
			{Name: "started_at", Type: Integer},
			{Name: "ended_at", Type: Integer, Nullable: true},
			{Name: "end", Type: Text, Nullable: true, Note: "open: stood_down, closed, killed, crashed, parked and others"},
			{Name: "exit", Type: Integer, Nullable: true},
			{Name: "transcript_path", Type: Text, Nullable: true},
			{Name: "transcript_digest", Type: Text, Nullable: true, Note: "PR-37; empty"},
			{Name: "source_id", Type: Integer},
			{Name: "native", Type: JSON, Nullable: true},
			{Name: "disputed", Type: Integer, Default: &sessionsFlagOff, Check: "disputed IN (0, 1)"},
		},
	})
	Register(Table{
		Name: "steps", Kind: Fact, PrimaryKey: []string{"id"},
		Note: "one turn: a prompt in, a stop out; today's prompts",
		Columns: []Column{
			{Name: "id", Type: Text, Note: "the runtime's prompt id"},
			{Name: "session_id", Type: Text},
			{Name: "run_id", Type: Text, Nullable: true, Note: "NULL: unattributed, never guessed"},
			{Name: "seq", Type: Integer},
			{Name: "started_at", Type: Integer},
			{Name: "ended_at", Type: Integer, Nullable: true, Note: "NULL while the turn is open"},
			{Name: "origin", Type: Text, Nullable: true, Note: "verbatim: human, peer, scheduled, system and others"},
			{Name: "from_action_id", Type: Text, Nullable: true, Note: "the tool call that delivered it"},
			{Name: "permission_mode", Type: Text, Nullable: true},
			{Name: "config_version_id", Type: Text, Nullable: true},
			{Name: "compacted", Type: Integer, Default: &sessionsFlagOff, Check: "compacted IN (0, 1)"},
			{Name: "source_id", Type: Integer},
			{Name: "at_offset", Type: Integer},
			{Name: "native", Type: JSON, Nullable: true},
			{Name: "disputed", Type: Integer, Default: &sessionsFlagOff, Check: "disputed IN (0, 1)"},
		},
	})
}
