package record

// The governance tables (D28): each incident
// candidate and what a person did with it, and each owner of one scope.
// Both are empty. Times are integer Unix
// milliseconds. A column that may be unread is nullable: NULL is unread,
// never 0 (R5).

// doraReserved is the note on each of the seven DORA report times: nothing
// writes them.
const doraReserved = "reserved: DORA, Delegated Regulation 2025/301 Art 5(1); nothing writes it"

// init registers incidents and leases, as registry.go asks of each table's
// file (#1502). Their column names repeat because tables share them.
//
//nolint:gochecknoinits,goconst // registry.go's rule; column names, not magic values
func init() {
	Register(Table{
		Name: "incidents", Kind: Fact, PrimaryKey: []string{"id"},
		Note: "one incident candidate and what a person did with it; none today",
		Columns: []Column{
			{Name: "id", Type: Text},
			{Name: "kind", Type: Text, Note: "configured: a broken rule, harm no rule covered, a repeated denial"},
			{Name: "severity", Type: Text, Note: "configured"},
			{Name: "status", Type: Text, Check: "status IN ('candidate', 'confirmed', 'dismissed')"},
			{Name: "run_id", Type: Text, Nullable: true},
			{Name: "decision_ids", Type: JSON, Nullable: true, Note: "the decisions behind it"},
			{Name: "event_ids", Type: JSON, Nullable: true, Note: "the events behind it"},
			{Name: "detected_at", Type: Integer},
			{Name: "confirmed_by", Type: Text, Nullable: true, Note: "a person's role id"},
			{Name: "confirmed_at", Type: Integer, Nullable: true},
			{Name: "reason", Type: Text, Nullable: true},
			{Name: "classified_major_at", Type: Integer, Nullable: true, Note: doraReserved},
			{Name: "initial_due_at", Type: Integer, Nullable: true, Note: doraReserved},
			{Name: "initial_sent_at", Type: Integer, Nullable: true, Note: doraReserved},
			{Name: "intermediate_due_at", Type: Integer, Nullable: true, Note: doraReserved},
			{Name: "intermediate_sent_at", Type: Integer, Nullable: true, Note: doraReserved},
			{Name: "final_due_at", Type: Integer, Nullable: true, Note: doraReserved},
			{Name: "final_sent_at", Type: Integer, Nullable: true, Note: doraReserved},
		},
	})
	Register(Table{
		Name: "leases", Kind: Fact, PrimaryKey: []string{"project", "scope_kind", "scope", "from_at"},
		Note: "one owner of one scope; none today",
		Columns: []Column{
			{Name: "project", Type: Text},
			{Name: "scope_kind", Type: Text},
			{Name: "scope", Type: Text},
			{Name: "from_at", Type: Integer},
			{Name: "agent", Type: Text},
			{Name: "run_id", Type: Text, Nullable: true},
			{Name: "to_at", Type: Integer, Nullable: true, Note: "NULL while it is held"},
			{Name: "released_by", Type: Text, Nullable: true},
		},
	})
}
