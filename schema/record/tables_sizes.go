package record

// How big each database is, a row a day: what doctor and the morning
// report read each database's growth from (#747). Times are integer Unix
// milliseconds; bytes NULL is a size that could not be read, never 0 (R5).

// init registers the table, as registry.go asks of each table's file
// (#1502).
//
//nolint:gochecknoinits,goconst // registry.go's rule; column names, not magic values
func init() {
	Register(Table{
		Name: "database_sizes", Kind: Auxiliary, Machine: true, PrimaryKey: []string{"machine", "database", "day"},
		Note: "one database's size on one day, the last measure of the day; the machine's database holds it",
		Columns: []Column{
			{Name: "machine", Type: Text},
			{Name: "database", Type: Text, Note: "machine, or fleet-<name>"},
			{Name: "day", Type: Time, Note: "the day's start, UTC"},
			{Name: "measured_at", Type: Time},
			{Name: "bytes", Type: Integer, Nullable: true, Check: "bytes >= 0", Note: "the file and its write-ahead log; NULL is unread"},
			{Name: "unread", Type: Text, Nullable: true, Check: "(bytes IS NULL) <> (unread IS NULL)",
				Note: "why bytes could not be read; a row holds a size or its reason, never both or neither"},
		},
	})
}
