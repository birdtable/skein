package spec

import "context"

// A Checker is a database that can be read whole, to find what of its file is
// damaged. Its error is for what kept it from checking at all; a table that
// can't be read is in its answer.
type Checker interface { //nolint:iface // a port: database/store fills it and database/upkeep calls it, outside spec
	Check(ctx context.Context) (DatabaseChecked, error)
}

// DatabaseChecked is each table of one database as a check read it, by name.
type DatabaseChecked struct {
	Tables []CheckedTable `json:"tables"`
}

// CheckedTable is one table's rows, every column of which was read, or why
// they can't be.
type CheckedTable struct {
	Table string `json:"table"`
	Rows  int64  `json:"rows"`
	Error string `json:"error,omitempty"`
}
