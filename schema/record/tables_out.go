package record

// What it produced and proved: each output a run made, and
// each recorded check of one. Times are integer Unix milliseconds. A column
// that may be unread is nullable: NULL is unread, never 0 (R5). An open
// column (12.5: artifacts.kind, proofs.claim, proofs.verdict) has no CHECK
// list. disputed is 1 when a second source gave another value; 12.2 omits it.

// outFlagOff and outClassFull are these tables' column defaults.
var (
	outFlagOff   = "0"
	outClassFull = "'full'"
)

// init registers artifacts and proofs, as registry.go asks of each
// table's file (#1502). Their column names repeat because tables share
// them.
//
//nolint:gochecknoinits,goconst // registry.go's rule; column names, not magic values
func init() {
	Register(Table{
		Name: "artifacts", Kind: Fact, PrimaryKey: []string{"id"},
		Note: "one output: a diff, a PR, a sent reply, a payment, a document version; today's commits and prs",
		Columns: []Column{
			{Name: "id", Type: Text},
			{Name: "run_id", Type: Text, Nullable: true},
			{Name: "session_id", Type: Text, Nullable: true},
			{Name: "kind", Type: Text, Note: "open: diff, pr, commit, reply, payment, document and others"},
			{Name: "external_system", Type: Text, Nullable: true},
			{Name: "external_id", Type: Text, Nullable: true},
			{Name: "external_version", Type: Text, Nullable: true},
			{Name: "digest", Type: Text, Nullable: true, Note: "the output's digest, or else its pointer"},
			{Name: "pointer", Type: Text, Nullable: true, Note: "where the output is, or else its digest"},
			{Name: "at", Type: Integer},
			{Name: "class", Type: Text, Default: &outClassFull, Check: "class IN ('full', 'redacted', 'hash', 'pointer')",
				Note: "the content class"},
			{Name: "source_id", Type: Integer},
			{Name: "at_offset", Type: Integer},
			{Name: "native", Type: JSON, Nullable: true, Note: "today's commit files, added and removed"},
			{Name: "disputed", Type: Integer, Default: &outFlagOff, Check: "disputed IN (0, 1)"},
		},
	})
	Register(Table{
		Name: "proofs", Kind: Fact, PrimaryKey: []string{"id"},
		Note: "one recorded check; today's outcomes of kind proven",
		Columns: []Column{
			{Name: "id", Type: Text},
			{Name: "run_id", Type: Text, Nullable: true},
			{Name: "artifact_id", Type: Text, Nullable: true},
			{Name: "tree_digest", Type: Text, Nullable: true, Note: "what was checked"},
			{Name: "claim", Type: Text, Note: "open"},
			{Name: "verdict", Type: Text, Note: "open: pass, fail, unread"},
			{Name: "checker_kind", Type: Text, Check: "checker_kind IN ('agent', 'ci', 'rule', 'person', 'holdout')"},
			{Name: "checker_id", Type: Text, Nullable: true},
			{Name: "checker_config_version_id", Type: Text, Nullable: true},
			{Name: "independent", Type: Integer, Default: &outFlagOff, Check: "independent IN (0, 1)",
				Note: "1 when the checker is not the author"},
			{Name: "evidence_pointer", Type: Text, Nullable: true},
			{Name: "at", Type: Integer},
			{Name: "source_id", Type: Integer},
			{Name: "disputed", Type: Integer, Default: &outFlagOff, Check: "disputed IN (0, 1)"},
		},
	})
}
