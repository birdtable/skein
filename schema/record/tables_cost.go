package record

// What it cost: one cause's share of one step's cost. The
// cause is skein's own three words, work, engine and team, so cause_kind
// has a CHECK list; cause_ref is free text, '' for work, else what caused
// it (brief, hook:<event>, refusal, note, message, cli:<command>, wake,
// hook:<name>, rule:<key>, adapter:<name>). Each share is counted from 0,
// and method says how it was had. Its key is three text columns, so 12.2
// declares it WITHOUT ROWID in SQLite. It stays empty.

// costZero and costNoRef are cost_lines' column defaults.
var (
	costZero  = "0"
	costNoRef = "''"
)

// init registers cost_lines, as registry.go asks of each table's file.
// Its column names repeat because tables share them.
//
//nolint:gochecknoinits,goconst // registry.go's rule; column names, not magic values
func init() {
	Register(Table{
		Name: "cost_lines", Kind: Fact, PrimaryKey: []string{"step_id", "cause_kind", "cause_ref"},
		Note: "one cause's share of one step's cost; WITHOUT ROWID in SQLite",
		Columns: []Column{
			{Name: "step_id", Type: Text},
			{Name: "cause_kind", Type: Text, Check: "cause_kind IN ('work', 'engine', 'team')"},
			{Name: "cause_ref", Type: Text, Default: &costNoRef,
				Note: "free text: '' for work; brief, hook:<event>, refusal, note, message, cli:<command>, wake, hook:<name>, rule:<key>, adapter:<name>"},
			{Name: "tokens_in", Type: Integer, Default: &costZero},
			{Name: "tokens_out", Type: Integer, Default: &costZero},
			{Name: "cache_read", Type: Integer, Default: &costZero},
			{Name: "cache_write", Type: Integer, Default: &costZero},
			{Name: "turns", Type: Integer, Default: &costZero,
				Note: "0 or 1 for the step; more for a cause that forced a turn, such as a wake"},
			{Name: "ms", Type: Integer, Default: &costZero},
			{Name: "method", Type: Text, Check: "method IN ('exact', 'measured', 'apportioned', 'estimated')"},
			{Name: "basis", Type: Text, Nullable: true, Note: "the rule used, for example bytes_share"},
			{Name: "vendor_units", Type: JSON, Nullable: true, Note: "the billing basis that paid"},
		},
	})
}
