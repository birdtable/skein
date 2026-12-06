package record

// What was asked: each item of the team's pattern as it was
// read, and each run, one agent's work on one item under one configuration
// version. The item is named work_items everywhere, never work, which is
// today's auxiliary table (tables_aux.go). A pattern's word is kept as it
// gave it: state and outcome_kind have no CHECK list. Times are integer
// Unix milliseconds. A column that may be unread is nullable: NULL is
// unread, never 0 (R5), and a run with no item is NULL, unattributed,
// never guessed. disputed is 1 when a second source gave another value;
// runs' scope, start_reason and legacy, and disputed on both, are the
// record's.

// init registers work_items and runs, as registry.go asks of each table's
// file (#1502). Their column names repeat because tables share them.
//
//nolint:gochecknoinits,goconst // registry.go's rule; column names, not magic values
func init() {
	Register(Table{
		Name: "work_items", Kind: Fact, PrimaryKey: []string{"pattern", "external_id"},
		Note: "one item of the team's pattern, read; today's work.ticket string",
		Columns: []Column{
			{Name: "pattern", Type: Text, Note: "the team's pattern the item is read through"},
			{Name: "external_id", Type: Text},
			{Name: "source_id", Type: Integer},
			{Name: "title_hash", Type: Text, Nullable: true},
			{Name: "state", Type: Text, Nullable: true, Note: "the pattern's own word, verbatim"},
			{Name: "scope", Type: JSON, Nullable: true, Note: "when the pattern has one"},
			{Name: "questions_open", Type: Integer, Nullable: true},
			{Name: "acceptance_ids", Type: JSON, Nullable: true},
			{Name: "read_at", Type: Integer},
			{Name: "external_version", Type: Text, Nullable: true},
			{Name: "disputed", Type: Integer, Default: defaultOf("0"), Check: "disputed IN (0, 1)"},
		},
	})
	Register(Table{
		Name: "runs", Kind: Fact, PrimaryKey: []string{"id"},
		Note: "one agent's work on one item under one configuration version",
		Columns: []Column{
			{Name: "id", Type: Text, Note: "a ULID"},
			{Name: "project", Type: Text},
			{Name: "agent", Type: Text},
			{Name: "machine", Type: Text},
			{Name: "work_item", Type: Text, Nullable: true, Note: "NULL: unattributed, never guessed"},
			{Name: "config_version_id", Type: Text},
			{Name: "started_at", Type: Integer},
			{Name: "ended_at", Type: Integer, Nullable: true},
			{Name: "outcome_kind", Type: Text, Nullable: true, Note: "open: a pattern's words"},
			{Name: "outcome_ref", Type: Text, Nullable: true},
			{Name: "interventions", Type: Integer, Default: defaultOf("0"),
				Note: "a count; a view really, kept as a column"},
			{Name: "level", Type: Text, Nullable: true},
			{Name: "scope", Type: JSON, Nullable: true, Note: "12.2 omits it"},
			{Name: "start_reason", Type: Text, Nullable: true,
				Note: "why the run started, from the started file; 12.2 omits it"},
			{Name: "tenant", Type: Text, Nullable: true},
			{Name: "region", Type: Text, Nullable: true},
			{Name: "disputed", Type: Integer, Default: defaultOf("0"), Check: "disputed IN (0, 1)"},
			{Name: "legacy", Type: Integer, Default: defaultOf("0"), Check: "legacy IN (0, 1)",
				Note: "1 for a run read from a ledger line written before the run id existed"},
		},
	})
}
