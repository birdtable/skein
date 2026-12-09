package record

// The auxiliary tables: eleven tables of today's
// index that 12.2 has no table for, which the view and the cards read.
// work and now_work give a session its ticket, session_totals is Claude's
// own total to reconcile against, received and backgrounds feed the file
// view, and starts and outcomes feed history. They are carried with their
// columns as today (internal/index's schema), outside the count of 29.
// Times are integer
// Unix milliseconds. A column that may be unread is nullable: NULL is
// unread, never 0 (R5). None of their checks uses GLOB, so each is as
// today. Every one but meta, tool_kinds and backgrounds is WITHOUT ROWID
// in SQLite today.

// auxAt is the check of a time these tables hold: a Unix millisecond, not
// a second.
const auxAt = " BETWEEN 1000000000000 AND 100000000000000"

// Their column defaults.
var (
	auxFlagOff = "0"
	auxNoRef   = "''"
)

// init registers the auxiliary tables, as registry.go asks of each table's file
// (#1502). Their column names repeat because tables share them.
//
//nolint:gochecknoinits,goconst,funlen // registry.go's rule; column names, not magic values; the tables in one init
func init() {
	Register(Table{
		Name: "meta", Kind: Auxiliary, PrimaryKey: []string{"key"},
		Note: "the index's own keys and values",
		Columns: []Column{
			{Name: "key", Type: Text},
			{Name: "value", Type: Text},
		},
	})
	Register(Table{
		Name: "tool_kinds", Kind: Auxiliary, PrimaryKey: []string{"tool"},
		Note: "what kind of tool each tool is, for action_cost_v",
		Columns: []Column{
			{Name: "tool", Type: Text},
			{Name: "kind", Type: Text,
				Check: "kind IN ('read', 'write', 'run', 'search', 'web', 'spawn', 'message', 'mcp', 'other')"},
		},
	})
	// tool_kinds' seed is ToolKinds, below, which a fleet's database holds from its making.
	Register(Table{
		Name: "session_totals", Kind: Auxiliary, PrimaryKey: []string{"session_id", "model"},
		Note: "Claude's own total for a session and model, the reconciliation target; the newest line wins",
		Columns: []Column{
			{Name: "session_id", Type: Text},
			{Name: "model", Type: Text},
			{Name: "tokens_in", Type: Integer},
			{Name: "tokens_out", Type: Integer},
			{Name: "thinking", Type: Integer},
			{Name: "cache_read", Type: Integer},
			{Name: "cache_write", Type: Integer},
			{Name: "web_searches", Type: Integer},
			{Name: "cost_usd", Type: Decimal, Nullable: true},
			{Name: "lines_added", Type: Integer, Nullable: true},
			{Name: "lines_removed", Type: Integer, Nullable: true},
			{Name: "api_ms", Type: Integer, Nullable: true},
			{Name: "api_ms_no_retry", Type: Integer, Nullable: true},
			{Name: "tool_ms", Type: Integer, Nullable: true},
			{Name: "at", Type: Time, Note: "the line's time"},
			{Name: "source_id", Type: Integer},
			{Name: "at_offset", Type: Integer},
		},
	})
	Register(Table{
		Name: "received", Kind: Auxiliary, PrimaryKey: []string{"source_id", "at_offset", "seq"},
		Note: "one message a session received, for the file view",
		Columns: []Column{
			{Name: "source_id", Type: Integer},
			{Name: "at_offset", Type: Integer},
			{Name: "seq", Type: Integer, Check: "seq >= 0", Note: "its place among its line's messages"},
			{Name: "session_id", Type: Text, Nullable: true},
			{Name: "at", Type: Time, Check: "at" + auxAt},
			{Name: "from_name", Type: Text, Nullable: true, Note: "the sender as the line names it, through redact"},
			{Name: "text_sum", Type: Text, Nullable: true, Note: "its text's key: sha256 of its words, 16 bytes, hex"},
			{Name: "msg_id", Type: Text, Nullable: true, Note: "Claude's msg_id, which the sender's messages.msg_id names"},
			{Name: "line_bytes", Type: Integer, Check: "line_bytes > 0", Note: "the line's length: with at_offset, where its text is"},
		},
	})
	Register(Table{
		Name: "backgrounds", Kind: Auxiliary, PrimaryKey: []string{"action_id"},
		Note: "one shell, monitor, workflow or subagent a session started in the background, for the file view",
		Columns: []Column{
			{Name: "action_id", Type: Text, Note: "the tool_use id that started it"},
			{Name: "session_id", Type: Text, Nullable: true},
			{Name: "kind", Type: Text, Check: "kind IN ('shell', 'monitor', 'workflow', 'subagent')"},
			{Name: "what", Type: Text, Nullable: true, Note: "a command, a description or a name, through redact, at most 120 bytes"},
			{Name: "at", Type: Time, Check: "at" + auxAt},
			{Name: "ended_at", Type: Time, Nullable: true, Check: "ended_at IS NULL OR ended_at >= at"},
			{Name: "status", Type: Text, Note: "launched, running, completed, failed, or the notification's word, verbatim"},
			{Name: "tokens", Type: Integer, Nullable: true, Check: "tokens IS NULL OR tokens >= 0",
				Note: "a foreground subagent's total, from its result"},
			{Name: "async", Type: Bool, Default: &auxFlagOff},
			{Name: "task_id", Type: Text, Nullable: true, Note: "the id its result named, which its notification names again"},
			{Name: "source_id", Type: Integer},
			{Name: "at_offset", Type: Integer, Note: "with source_id, the line that started it"},
		},
	})
	Register(Table{
		Name: "starts", Kind: Auxiliary, PrimaryKey: []string{"source_id", "at_offset"},
		Note: "one start in the ledger, for history",
		Columns: []Column{
			{Name: "source_id", Type: Integer},
			{Name: "at_offset", Type: Integer},
			{Name: "at", Type: Time, Check: "at" + auxAt},
		},
	})
	Register(Table{
		Name: "job_takes", Kind: Auxiliary, PrimaryKey: []string{"source_id", "at_offset"},
		Note: "one hold of a machine job's slot, written at its release",
		Columns: []Column{
			{Name: "source_id", Type: Integer},
			{Name: "at_offset", Type: Integer},
			{Name: "project", Type: Text, Nullable: true},
			{Name: "by", Type: Text, Nullable: true, Note: "who took it; NULL: a person"},
			{Name: "job", Type: Text},
			{Name: "command", Type: Text, Note: "masked, through redact"},
			{Name: "started_at", Type: Time, Check: "started_at" + auxAt},
			{Name: "ended_at", Type: Time, Check: "ended_at >= started_at"},
			{Name: "waited_s", Type: Integer, Check: "waited_s >= 0"},
		},
	})
	Register(Table{
		Name: "now_lines", Kind: Auxiliary, PrimaryKey: []string{"source_id", "at_offset"},
		Note: "one NOW line of a run log",
		Columns: []Column{
			{Name: "source_id", Type: Integer},
			{Name: "at_offset", Type: Integer},
			{Name: "at", Type: Time, Check: "at" + auxAt},
			{Name: "project", Type: Text},
			{Name: "agent", Type: Text},
			{Name: "ticket", Type: Text, Nullable: true, Note: "'owner/repo#123'; NULL: it names none"},
		},
	})
	Register(Table{
		Name: "now_work", Kind: Auxiliary, PrimaryKey: []string{"session_id", "source_id", "at_offset"},
		Note: "the ticket a NOW line gives a session, from its time to the next",
		Columns: []Column{
			{Name: "session_id", Type: Text},
			{Name: "project", Type: Text},
			{Name: "agent", Type: Text},
			{Name: "from_at", Type: Time, Check: "from_at" + auxAt},
			{Name: "to_at", Type: Time, Nullable: true, Check: "to_at IS NULL OR to_at >= from_at"},
			{Name: "ticket", Type: Text},
			{Name: "source_id", Type: Integer},
			{Name: "at_offset", Type: Integer, Note: "with source_id, the NOW line's"},
		},
	})
	Register(Table{
		Name: "work", Kind: Auxiliary, PrimaryKey: []string{"session_id", "how", "from_at"},
		Note: "the ticket a session worked on, and how it was known",
		Columns: []Column{
			{Name: "session_id", Type: Text},
			{Name: "how", Type: Text, Check: "how IN ('dispatch', 'pr-link', 'branch', 'now-line')"},
			{Name: "from_at", Type: Time, Check: "from_at" + auxAt},
			{Name: "to_at", Type: Time, Nullable: true, Check: "to_at IS NULL OR to_at >= from_at"},
			{Name: "ticket", Type: Text, Note: "'owner/repo#123'"},
			{Name: "source_id", Type: Integer},
			{Name: "at_offset", Type: Integer},
		},
	})
	Register(Table{
		Name: "outcomes", Kind: Auxiliary, PrimaryKey: []string{"ticket", "at", "kind", "ref"},
		Note: "what became of a ticket, for history",
		Columns: []Column{
			{Name: "ticket", Type: Text},
			{Name: "at", Type: Time, Check: "at" + auxAt},
			{Name: "kind", Type: Text,
				Check: "kind IN ('pr_opened', 'refused', 'proven', 'failed_gate', 'merged', 'reverted', 'closed_unmerged')"},
			{Name: "ref", Type: Text, Default: &auxNoRef, Note: "the PR, the commit, the run log's line"},
			{Name: "machine", Type: Text},
			{Name: "source_id", Type: Integer},
			{Name: "at_offset", Type: Integer},
		},
	})
}

// A ToolKind is one of tool_kinds' rows: a tool by its name and its kind.
type ToolKind struct {
	Tool, Kind string
}

// ToolKinds is tool_kinds' seed: Claude Code's own tools, each by the kind
// kind_tokens_v counts its tokens under. A tool it leaves out, an MCP
// server's among them, reads as unclassed with its name.
func ToolKinds() []ToolKind {
	const read, search, write, run, web, spawn = "read", "search", "write", "run", "web", "spawn"
	return []ToolKind{
		{"Read", read}, {"NotebookRead", read},
		{"Grep", search}, {"Glob", search}, {"ToolSearch", search},
		{"Edit", write}, {"Write", write}, {"NotebookEdit", write},
		{"Bash", run}, {"Monitor", run}, {"TaskStop", run},
		{"WebFetch", web}, {"WebSearch", web},
		{"Agent", spawn}, {"Task", spawn}, {"Workflow", spawn},
		{"SendMessage", "message"},
	}
}
