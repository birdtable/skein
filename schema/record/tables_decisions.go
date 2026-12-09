package record

// What it decided: each guard decision, approval,
// answer or oversight act, and each join between a skein entity and an
// outside item. Times are integer Unix milliseconds. A column that may be
// unread is nullable: NULL is unread, never 0. decisions.disputed is
// 1 when a second source gave another value; 12.2
// omits it, and links does not carry it.

// decisionsFlagOff is these tables' default for a 0-or-1 flag.
var decisionsFlagOff = "0"

// init registers decisions and links, as registry.go asks of each table's
// file. Their column names repeat because tables share them.
//
//nolint:gochecknoinits,goconst // registry.go's rule; column names, not magic values
func init() {
	Register(Table{
		Name: "decisions", Kind: Fact, PrimaryKey: []string{"id"},
		Note: "one guard decision, approval, answer or oversight act; today's guard.decision events and the ledger's actions",
		Columns: []Column{
			{Name: "id", Type: Text},
			{Name: "run_id", Type: Text, Nullable: true},
			{Name: "step_id", Type: Text, Nullable: true},
			{Name: "tool_call_id", Type: Text, Nullable: true},
			{Name: "kind", Type: Text,
				Check: "kind IN ('guard', 'approval', 'answer', 'oversight', 'park', 'stop', 'release')"},
			{Name: "by", Type: Text, Note: "an agent, a person's role id, or skein"},
			{Name: "rule_key", Type: Text, Nullable: true, Note: "the rule that decided, or else the hook"},
			{Name: "hook_name", Type: Text, Nullable: true, Note: "the hook that decided, or else the rule"},
			{Name: "outcome", Type: Text,
				Check: "outcome IN ('allow', 'deny', 'approve', 'reject', 'answered', 'unread')"},
			{Name: "reason_code", Type: Text, Nullable: true, Note: "a code, never text"},
			{Name: "bound_to", Type: Text, Nullable: true,
				Note: "the diff or tree digest an approval is bound to, voided when it changes (PR-17)"},
			{Name: "asked_at", Type: Time, Nullable: true},
			{Name: "decided_at", Type: Time, Nullable: true, Note: "NULL while it waits"},
			{Name: "source_id", Type: Integer},
			{Name: "ledger_machine", Type: Text, Nullable: true, Note: "the ledger line that recorded it; NULL for a decision read from a guard event"},
			{Name: "ledger_seq", Type: Integer, Nullable: true, Note: "the ledger line that recorded it; NULL for a decision read from a guard event"},
			{Name: "disputed", Type: Bool, Default: &decisionsFlagOff},
			{Name: "digest", Type: Text, Nullable: true, Note: "an answer's text, by its sha256; NULL for any other kind"},
			{Name: "opinion", Type: Text, Nullable: true, Note: "the agent whose opinion an answer took; NULL where it took none"},
		},
	})
	Register(Table{
		Name: "links", Kind: Fact, PrimaryKey: []string{"entity_kind", "entity_id", "system", "external_id"},
		Note: "one join between a skein entity and an outside item; today the ticket on work, commits and prs",
		Columns: []Column{
			{Name: "entity_kind", Type: Text},
			{Name: "entity_id", Type: Text},
			{Name: "system", Type: Text},
			{Name: "external_id", Type: Text},
			{Name: "relation", Type: Text,
				Check: "relation IN ('worked_on', 'opened', 'merged', 'ran', 'deployed', 'reviewed', 'commented')"},
			{Name: "at", Type: Time},
			{Name: "external_version", Type: Text, Nullable: true},
			{Name: "source_id", Type: Integer},
		},
	})
}
