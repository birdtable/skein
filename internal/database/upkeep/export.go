//go:build cgo

package upkeep

import (
	"context"
	"fmt"
	"io"
	"slices"

	"github.com/birdtable/skein/internal/database/store"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// exporter is a database that exports itself to Parquet: a fleet's writer.
type exporter interface {
	Export(ctx context.Context, name string) (string, store.Manifest, error)
}

// Export writes db's tables to Parquet in a new folder name beside it, then
// checks the folder against its sum and answers the manifest the check
// read, which must be the one written.
func (Databases) Export(ctx context.Context, db io.Closer, name string) (spec.EngineExported, error) {
	e, ok := db.(exporter)
	if !ok {
		return spec.EngineExported{}, fmt.Errorf("a database of the kind %T is not exported", db)
	}
	dir, wrote, err := e.Export(ctx, name)
	if err != nil {
		return spec.EngineExported{}, err
	}
	checked, err := store.CheckExport(dir)
	if err != nil {
		return spec.EngineExported{}, err
	}
	if !slices.Equal(checked.Tables, wrote.Tables) {
		return spec.EngineExported{}, fmt.Errorf("the export at %s reads back another manifest than the one written", dir)
	}
	out := spec.EngineExported{Folder: dir}
	for _, t := range checked.Tables {
		out.Tables = append(out.Tables, spec.ExportedTable{Name: t.Name, File: t.File, Rows: t.Rows})
	}
	return out, nil
}
