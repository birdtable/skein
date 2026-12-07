package door

import (
	"context"
	"fmt"
	"net/http"
	"path/filepath"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// A Restorer restores an owned fleet's database from one of its backups,
// and answers where the replaced one is kept.
type Restorer interface {
	Restore(ctx context.Context, name, backup string) (string, error)
}

// restoreRoute adds the restore to mux, where k can make one: a backup that
// is not an absolute, clean path is refused. A restore begun is finished
// whether or not its caller waits for the answer.
func restoreRoute(mux *http.ServeMux, k Keeper) {
	re, ok := k.(Restorer)
	if !ok {
		return
	}
	mux.HandleFunc("POST "+spec.EngineRestorePath, func(w http.ResponseWriter, r *http.Request) {
		var m spec.EngineRestore
		if !read(w, r, &m, &m.Contract) {
			return
		}
		if !filepath.IsAbs(m.Backup) || filepath.Clean(m.Backup) != m.Backup {
			refuse(w, http.StatusBadRequest, fmt.Errorf("a backup is an absolute, clean path: got %q", m.Backup))
			return
		}
		kept, err := re.Restore(context.WithoutCancel(r.Context()), m.Name, m.Backup)
		if err != nil {
			refused(w, err)
			return
		}
		answer(w, http.StatusOK, spec.EngineRestored{Contract: spec.ContractVersion, Kept: kept})
	})
}
