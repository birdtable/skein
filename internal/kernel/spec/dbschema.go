package spec

import "context"

// A DatabaseSchema is the record's layout as one open database has it: the
// version its last step left it at, and the tables and views it holds, the
// table of its versions among them. All three are read from the database,
// so a database with no view has 0.
type DatabaseSchema struct {
	Version int `json:"version"`
	Tables  int `json:"tables"`
	Views   int `json:"views"`
}

// DatabaseSchemaReader is one open database's read of its own layout.
type DatabaseSchemaReader interface { //nolint:iface // port: the store and skein-database's client implement it and the Engine calls it, outside this package
	DatabaseSchema(ctx context.Context) (DatabaseSchema, error)
}

// A HeldSchema is one database the Engine knows, "machine" or
// "fleet-<name>" as a backup names it, and its layout. Open says whether
// the Engine held it open when asked: one that was not is not opened to be
// read. Unread says why an open one could not be read, or why the Engine
// does not own the fleet of one that is not open. Schema is read only where
// Open is true and Unread is empty (R5).
type HeldSchema struct {
	Database string         `json:"database"`
	Open     bool           `json:"open"`
	Schema   DatabaseSchema `json:"schema"`
	Unread   string         `json:"unread,omitempty"`
}

// DatabaseSchemasReader is the layout of each database the Engine knows, the
// machine's first and then each fleet's by name: what doctor holds.
type DatabaseSchemasReader interface { //nolint:iface // port: the engine's client implements it and doctor calls it, outside this package
	DatabaseSchemas(ctx context.Context) ([]HeldSchema, error)
}

// EngineDatabaseSchemasPath is the socket's read of the databases' layouts.
const EngineDatabaseSchemasPath = "/machine/database-schemas"

// EngineSchemas answers a read of EngineDatabaseSchemasPath.
type EngineSchemas struct {
	Contract int          `json:"contract"`
	Schemas  []HeldSchema `json:"schemas"`
}
