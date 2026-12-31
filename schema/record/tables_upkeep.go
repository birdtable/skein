package record

// How each database is kept in shape: what its sweep keeps, how big it may
// grow and, of the machine's, the standing backup. The Engine writes a row
// as it reads the settings files, and upkeep reads the row and no file.
// Spans of time are whole milliseconds.

// init registers the table, as registry.go asks of each table's file.
//
//nolint:gochecknoinits,goconst // registry.go's rule; column names, not magic values
func init() {
	Register(Table{
		Name: "upkeep_settings", Kind: Live, Machine: true, PrimaryKey: []string{"database"},
		Note: "how one database is kept in shape, as the settings files last read; the machine's database holds it",
		Columns: []Column{
			{Name: "database", Type: Text, Check: "database = 'machine' OR database LIKE 'fleet-_%'", Note: "machine, or fleet-<name>"},
			{Name: "keep_days", Type: Integer, Check: "keep_days >= 0", Note: "how long a session's detail is kept; 0 is for good"},
			{Name: "keep_from", Type: Text, Note: "the setting that gave keep_days, or the default"},
			{Name: "keep_config", Type: Text, Nullable: true, Note: "the version of the file that setting is in; NULL: the default"},
			{Name: "sweep_every_ms", Type: Integer, Check: "sweep_every_ms > 0", Note: "how often it is swept"},
			{Name: "edge_ok_days", Type: Integer, Check: "edge_ok_days >= 0", Note: "how long skein's outside calls that worked are kept row by row; 0 is for good"},
			{Name: "edge_failed_days", Type: Integer, Check: "edge_failed_days >= 0", Note: "the same for the calls that failed"},
			{Name: "max_bytes", Type: Integer, Check: "max_bytes >= 0", Note: "how big its file may grow; 0 is no limit"},
			{Name: "backup_to", Type: Text, Nullable: true, Note: "the standing backup's folder, in the machine's row; NULL: none is named"},
			{Name: "backup_every_ms", Type: Integer, Nullable: true, Check: "backup_every_ms >= 0", Note: "how old a newest backup may grow, in the machine's row; 0 is no schedule"},
			{Name: "backup_keep", Type: Integer, Nullable: true, Check: "backup_keep >= 0", Note: "how many backups of each database are kept, in the machine's row"},
			{Name: "set_at", Type: Time, Note: "when the row was last written"},
			{Name: "unread", Type: Text, Nullable: true, Note: "why the settings files can't be read now, and then the values are the last ones read; NULL: they were read"},
		},
	})
}
