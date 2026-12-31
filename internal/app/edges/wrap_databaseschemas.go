package edges

import (
	"context"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// WrapDatabaseSchemasReader returns a spec.DatabaseSchemasReader that reads
// through r, one edge event per read.
func WrapDatabaseSchemasReader(schemas spec.DatabaseSchemasReader, r *Recorder, l Link) (spec.DatabaseSchemasReader, error) {
	if err := Register(l); err != nil {
		return nil, err
	}
	return schemasEdge{schemas: schemas, r: r, adapter: l.Adapter}, nil
}

type schemasEdge struct {
	schemas spec.DatabaseSchemasReader
	r       *Recorder
	adapter string
}

// DatabaseSchemas is spec.DatabaseSchemasReader's, recorded.
func (w schemasEdge) DatabaseSchemas(ctx context.Context) (got []spec.HeldSchema, err error) {
	err = w.r.CallContext(ctx, w.adapter, "database-schemas", "", func() (Sent, error) {
		got, err = w.schemas.DatabaseSchemas(ctx)
		return Sent{}, err
	})
	return got, err
}
