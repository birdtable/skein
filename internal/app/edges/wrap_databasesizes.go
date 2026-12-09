package edges

import (
	"context"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// WrapDatabaseSizeReader returns a spec.DatabaseSizeReader that reads
// through r, one edge event per read, its target the machine.
func WrapDatabaseSizeReader(sizes spec.DatabaseSizeReader, r *Recorder, l Link) (spec.DatabaseSizeReader, error) {
	if err := Register(l); err != nil {
		return nil, err
	}
	return sizesEdge{sizes: sizes, r: r, adapter: l.Adapter}, nil
}

type sizesEdge struct {
	sizes   spec.DatabaseSizeReader
	r       *Recorder
	adapter string
}

// DatabaseSizes is spec.DatabaseSizeReader's DatabaseSizes, recorded.
func (w sizesEdge) DatabaseSizes(ctx context.Context, machine string, since time.Time) (got []spec.DatabaseSize, err error) {
	err = w.r.CallContext(ctx, w.adapter, "database-sizes", machine, func() (Sent, error) {
		got, err = w.sizes.DatabaseSizes(ctx, machine, since)
		return Sent{}, err
	})
	return got, err
}
