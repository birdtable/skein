package spec

import "context"

// EngineExportPath is the socket's call that exports an owned fleet's
// database to Parquet.
const EngineExportPath = "/export"

// EngineExport asks the engine to export the database of the fleet it owns
// by Project into a new folder Name: one folder's name with no path in it,
// beside the database, or the new folder's full path.
type EngineExport struct {
	Contract int    `json:"contract"`
	Project  string `json:"project"`
	Name     string `json:"name"`
}

// An ExportedTable is one table of an export: its name, its file in the
// export's data folder and the rows written to it.
type ExportedTable struct {
	Name string `json:"name"`
	File string `json:"file"`
	Rows int64  `json:"rows"`
}

// EngineExported answers an export: the folder it was written to and its
// tables, as its checked manifest counts them.
type EngineExported struct {
	Contract int             `json:"contract"`
	Folder   string          `json:"folder"`
	Tables   []ExportedTable `json:"tables"`
}

// EngineExports is the export of an owned fleet's database, as a client of
// the engine's socket asks for it: Export writes every table of fleet's
// database to a Parquet file in a new folder name, beside it or at the full
// path name is, checks what it
// wrote, and answers it. A socket that does not answer is ErrEngineDown.
type EngineExports interface { //nolint:iface // port: the engine's client implements it and the command calls it, outside this package
	Export(ctx context.Context, fleet, name string) (EngineExported, error)
}
