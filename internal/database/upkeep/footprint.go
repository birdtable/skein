package upkeep

// What each open database takes, in memory and on disk.

import (
	"context"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// footprinter is an open database that reads what DuckDB holds of it in
// memory and in temporary files (store.Writer.Footprint).
type footprinter interface {
	Footprint(ctx context.Context) (spec.DatabaseMemory, error)
}

// Footprints is what each database in held takes, read now, none closed
// meanwhile.
func (k *Keeper) Footprints(ctx context.Context, held spec.HeldDatabases) []spec.EngineDatabase {
	out := []spec.EngineDatabase{}
	held.WhileOpen(func(all []spec.HeldDatabase) {
		for _, h := range all {
			out = append(out, k.footprint(ctx, h))
		}
	})
	return out
}

// footprint is h's reading: each value read, or nil with why it was not (R5).
func (k *Keeper) footprint(ctx context.Context, h spec.HeldDatabase) spec.EngineDatabase {
	d := spec.EngineDatabase{Name: h.Name}
	if fp, ok := h.DB.(footprinter); !ok {
		d.Unread = append(d.Unread, "memory: this database does not read its own")
	} else if m, err := fp.Footprint(ctx); err != nil {
		d.Unread = append(d.Unread, "memory: "+err.Error())
	} else {
		total := m.Total()
		d.Memory, d.MemoryBytes, d.TempFiles, d.TempBytes = m.Tags, &total, &m.TempFiles, &m.TempBytes
		if d.Memory == nil {
			d.Memory = []spec.MemoryTag{}
		}
	}
	if k.Disk == nil {
		return withUnread(d, "files: this engine reads no database's files")
	}
	file, wal, err := k.Disk.Files(h.Name)
	if err != nil {
		return withUnread(d, "files: "+err.Error())
	}
	d.FileBytes, d.WALBytes = &file, &wal
	return d
}

// withUnread is d with why appended to its Unread.
func withUnread(d spec.EngineDatabase, why string) spec.EngineDatabase {
	d.Unread = append(d.Unread, why)
	return d
}
