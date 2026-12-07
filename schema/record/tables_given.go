package record

// What a Host was last given for a fleet: copies it reads without waiting
// for the link to whoever gave them. Each row is written over when it is
// given again, and given_at is its age.

// init registers given_config, given_leases, given_limits, given_approvals
// and given_scopes, as registry.go asks of each table's file. Their column
// names repeat because tables share them.
//
//nolint:gochecknoinits,goconst // registry.go's rule; column names, not magic values
func init() {
	project := Column{Name: "project", Type: Text, Note: "the fleet"}
	given := Column{Name: "given_at", Type: Time, Note: "when the Host was given it: its age is counted from here"}
	Register(Table{
		Name: "given_config", Kind: Live, PrimaryKey: []string{"project", "agent"},
		Note: "the configuration the Host was last given for one agent",
		Columns: []Column{
			project,
			{Name: "agent", Type: Text},
			{Name: "config_version_id", Type: Text, Note: "which version it is"},
			{Name: "effective", Type: JSON, Note: "the effective configuration itself"},
			given,
		},
	})
	Register(Table{
		Name: "given_leases", Kind: Live, PrimaryKey: []string{"project", "scope_kind", "scope"},
		Note: "the owner of one scope, as the Host was last told",
		Columns: []Column{
			project,
			{Name: "scope_kind", Type: Text},
			{Name: "scope", Type: Text},
			{Name: "agent", Type: Text, Note: "who holds it"},
			given,
		},
	})
	Register(Table{
		Name: "given_limits", Kind: Live, PrimaryKey: []string{"project", "name"},
		Note: "one limit the Host was last given for a fleet",
		Columns: []Column{
			project,
			{Name: "name", Type: Text, Note: "open: the limit's own name"},
			{Name: "amount", Type: Integer, Check: "amount >= 0"},
			given,
		},
	})
	Register(Table{
		Name: "given_approvals", Kind: Live, PrimaryKey: []string{"project", "decision_id"},
		Note: "one approval the Host was last told of",
		Columns: []Column{
			project,
			{Name: "decision_id", Type: Text, Note: "the decision it copies"},
			{Name: "outcome", Type: Text, Note: "the decision's own word"},
			{Name: "bound_to", Type: Text, Nullable: true, Note: "the diff or tree digest it holds for"},
			given,
		},
	})
	Register(Table{
		Name: "given_scopes", Kind: Live, PrimaryKey: []string{"project", "pattern", "external_id"},
		Note: "the scope of one work item, as the Host was last given it",
		Columns: []Column{
			project,
			{Name: "pattern", Type: Text, Note: "the pattern the item is read through"},
			{Name: "external_id", Type: Text},
			{Name: "scope", Type: JSON},
			given,
		},
	})
}
