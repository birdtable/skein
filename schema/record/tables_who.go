package record

// Who and where: the machines, who each agent was over a
// span, and the effective configurations they ran under (11.3). Times are
// integer Unix milliseconds. A column that may be unread is nullable: NULL
// is unread, never 0 (R5).

// init registers the four tables, as registry.go asks of each table's
// file (#1502). Their column names repeat because tables share them.
//
//nolint:gochecknoinits,goconst // registry.go's rule; column names, not magic values
func init() {
	Register(Table{
		Name: "machines", Kind: Fact, PrimaryKey: []string{"machine"},
		Note: "one machine; its region and tenant tags are D13's",
		Columns: []Column{
			{Name: "machine", Type: Text},
			{Name: "region", Type: Text, Nullable: true},
			{Name: "tenant", Type: Text, Nullable: true},
			{Name: "first_seen_at", Type: Integer},
			{Name: "last_seen_at", Type: Integer},
			{Name: "declared", Type: JSON, Nullable: true, Note: "memory, slots, runtimes, launchers (PR-76)"},
		},
	})
	Register(Table{
		Name: "agent_versions", Kind: Fact, PrimaryKey: []string{"machine", "project", "agent", "from_at"},
		Note: "who an agent was over a span; today's agents table, with a version",
		Columns: []Column{
			{Name: "machine", Type: Text},
			{Name: "project", Type: Text},
			{Name: "agent", Type: Text},
			{Name: "from_at", Type: Integer},
			{Name: "to_at", Type: Integer, Nullable: true, Note: "NULL while the span is open"},
			{Name: "kind", Type: Text, Nullable: true},
			{Name: "team", Type: Text, Nullable: true},
			{Name: "reports_to", Type: Text, Nullable: true},
			{Name: "runtime", Type: Text, Nullable: true},
			{Name: "model", Type: Text, Nullable: true},
			{Name: "effort", Type: Text, Nullable: true},
			{Name: "account", Type: Text, Nullable: true, Note: "a label, never a credential (R6)"},
			{Name: "config_version_id", Type: Text, Nullable: true},
			{Name: "native", Type: JSON, Nullable: true, Note: "the runtime's own detail: today's permission_mode"},
		},
	})
	Register(Table{
		Name: "config_versions", Kind: Fact, PrimaryKey: []string{"id"},
		Note: "one effective configuration (11.3), stored as config/<hash>.json",
		Columns: []Column{
			{Name: "id", Type: Text, Note: "a sha256 prefix (11.3)"},
			{Name: "project", Type: Text, Nullable: true},
			{Name: "agent", Type: Text, Nullable: true},
			{Name: "roster_version_id", Type: Text, Nullable: true},
			{Name: "template_name", Type: Text, Nullable: true},
			{Name: "template_version", Type: Text, Nullable: true},
			{Name: "template_digest", Type: Text, Nullable: true},
			{Name: "runtime", Type: Text, Nullable: true},
			{Name: "runtime_version", Type: Text, Nullable: true, Note: "NULL is unread"},
			{Name: "model", Type: Text, Nullable: true},
			{Name: "effort", Type: Text, Nullable: true},
			{Name: "skein_version", Type: Text, Nullable: true},
			{Name: "machine_profile", Type: Text, Nullable: true},
			{Name: "first_seen_at", Type: Integer},
			{Name: "last_seen_at", Type: Integer},
			{Name: "stored_at", Type: Text, Nullable: true, Note: "a pointer to config/<hash>.json"},
			{Name: "legacy", Type: Integer, Default: defaultOf("0"), Check: "legacy IN (0, 1)",
				Note: "1 for a version read from before versions were stored; 12.2 omits it"},
		},
	})
	Register(Table{
		Name: "config_parts", Kind: Fact, PrimaryKey: []string{"config_version_id", "part_kind", "name"},
		Note: "one file, hook or rule inside a configuration version",
		Columns: []Column{
			{Name: "config_version_id", Type: Text},
			{Name: "part_kind", Type: Text},
			{Name: "name", Type: Text},
			{Name: "digest", Type: Text, Nullable: true},
			{Name: "level", Type: Text, Nullable: true},
			{Name: "mode", Type: Text, Nullable: true, Note: "a hook's"},
			{Name: "value_digest", Type: Text, Nullable: true, Note: "a rule's"},
		},
	})
}

// defaultOf is a pointer to s, for a column's Default.
func defaultOf(s string) *string { return &s }
