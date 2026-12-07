package edges

import (
	"context"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// WrapEngineBackups returns a spec.EngineBackups that calls b through r, one
// edge event per request, and l, the engine door's row, registered in
// Linked; it is an error only where Register refuses l. It holds no state of
// its own and changes no argument and no result (7.7 rule 10).
func WrapEngineBackups(b spec.EngineBackups, r *Recorder, l Link) (spec.EngineBackups, error) {
	if err := Register(l); err != nil {
		return nil, err
	}
	return engineBackupsEdge{b: b, r: r, adapter: l.Adapter}, nil
}

type engineBackupsEdge struct {
	b       spec.EngineBackups
	r       *Recorder
	adapter string
}

// Held is spec.EngineBackups' Held, recorded.
func (w engineBackupsEdge) Held(ctx context.Context) (spec.EngineFleets, error) {
	var out spec.EngineFleets
	err := w.r.CallContext(ctx, w.adapter, "fleets", "", func() (Sent, error) {
		var err error
		out, err = w.b.Held(ctx)
		return Sent{}, err
	})
	return out, err
}

// Backup is spec.EngineBackups' Backup, recorded.
func (w engineBackupsEdge) Backup(ctx context.Context, folder string, keep int) ([]spec.DatabaseBackup, error) {
	var out []spec.DatabaseBackup
	err := w.r.CallContext(ctx, w.adapter, "backup", "", func() (Sent, error) {
		var err error
		out, err = w.b.Backup(ctx, folder, keep)
		return Sent{}, err
	})
	return out, err
}

// Last is spec.EngineBackups' Last, recorded.
func (w engineBackupsEdge) Last(ctx context.Context, folder string) ([]spec.DatabaseBackup, error) {
	var out []spec.DatabaseBackup
	err := w.r.CallContext(ctx, w.adapter, "backups", "", func() (Sent, error) {
		var err error
		out, err = w.b.Last(ctx, folder)
		return Sent{}, err
	})
	return out, err
}
