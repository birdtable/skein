package process

// What each database the Engine holds open takes, in memory and on disk, as
// the engine-run answer says it (ownrun.go).

import (
	"context"
	"maps"
	"runtime"
	"slices"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// A Filer reads the bytes on disk of a database Databases opens, by the
// name a backup gives it ("machine" or "fleet-<name>"): its file and its
// write-ahead log apart. A Databases that is no Filer reads none.
type Filer interface {
	Files(name string) (file, wal int64, err error)
}

// footprinter is an open database that reads what DuckDB holds of it in
// memory and in temporary files (store.Writer.Footprint).
type footprinter interface {
	Footprint(ctx context.Context) (spec.DatabaseMemory, error)
}

// footprints is each database the engine holds open, the machine's first and
// then each owned fleet's by name, read now. A database closes under no read:
// copying is held for reading, as a backup holds it.
func (f *Fleets) footprints(ctx context.Context) []spec.EngineDatabase {
	defer f.caughtUp()
	f.copying.RLock()
	defer f.copying.RUnlock()
	f.mu.Lock()
	type open struct {
		name string
		db   any
	}
	all := []open{}
	if f.machine != nil {
		all = append(all, open{"machine", f.machine})
	}
	for _, name := range slices.Sorted(maps.Keys(f.dbs)) {
		all = append(all, open{"fleet-" + name, f.dbs[name]})
	}
	files := f.files
	f.mu.Unlock()
	out := make([]spec.EngineDatabase, 0, len(all))
	for _, o := range all {
		out = append(out, footprint(ctx, o.name, o.db, files))
	}
	return out
}

// footprint is db's reading under name: each value read, or nil with why
// it was not (R5).
func footprint(ctx context.Context, name string, db any, files Filer) spec.EngineDatabase {
	d := spec.EngineDatabase{Name: name}
	if fp, ok := db.(footprinter); !ok {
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
	if files == nil {
		return withUnread(d, "files: this engine reads no database's files")
	}
	file, wal, err := files.Files(name)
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

// goMemory is this process's Go memory now. ReadMemStats stops the world
// for a moment, once an ask: the engine-run read is a person's, not a
// hook's.
func goMemory() spec.EngineGoMemory {
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	return spec.EngineGoMemory{HeapInuse: int64(ms.HeapInuse), Sys: int64(ms.Sys)} //nolint:gosec // a process's memory is far below 2^63
}

// processes is the Engine and each process it started, as Config.Processes
// reads them, with the Engine's own Go memory in its row. None read is an
// empty list, never a missing key.
func (f *Fleets) processes() []spec.EngineProcess {
	if f.procs == nil {
		return []spec.EngineProcess{}
	}
	out := f.procs()
	g := goMemory()
	for i := range out {
		if out[i].Role == spec.ProcessEngine {
			out[i].GoHeapInuse, out[i].GoSys = &g.HeapInuse, &g.Sys
		}
	}
	if out == nil {
		out = []spec.EngineProcess{}
	}
	return out
}
