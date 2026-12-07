package door

import (
	"context"
	"fmt"
	"net/http"
	"path/filepath"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// A Backer backs up every database the engine holds into folder, keeping
// the newest keep of each: one entry per database, a failure said in its
// own. Last is each of those databases' newest backup in folder.
type Backer interface {
	Backup(ctx context.Context, folder string, keep int) []spec.DatabaseBackup
	Last(folder string) []spec.DatabaseBackup
}

// backupRoute adds the backup to mux, where k can make one: a folder that
// is not an absolute, clean path, or a keep under 1, is refused.
func backupRoute(mux *http.ServeMux, k Keeper) {
	b, ok := k.(Backer)
	if !ok {
		return
	}
	mux.HandleFunc("GET "+spec.EngineBackupPath, func(w http.ResponseWriter, r *http.Request) {
		folder := r.URL.Query().Get("folder")
		if !filepath.IsAbs(folder) || filepath.Clean(folder) != folder {
			refuse(w, http.StatusBadRequest, fmt.Errorf("backups are in an absolute, clean folder: got %q", folder))
			return
		}
		answer(w, http.StatusOK, spec.EngineBackedUp{Contract: spec.ContractVersion, Backups: b.Last(folder)})
	})
	mux.HandleFunc("POST "+spec.EngineBackupPath, func(w http.ResponseWriter, r *http.Request) {
		var m spec.EngineBackup
		if !read(w, r, &m, &m.Contract) {
			return
		}
		if !filepath.IsAbs(m.Folder) || filepath.Clean(m.Folder) != m.Folder || m.Keep < 1 {
			refuse(w, http.StatusBadRequest, fmt.Errorf("a backup goes to an absolute, clean folder and keeps 1 or more: got %q and %d", m.Folder, m.Keep))
			return
		}
		answer(w, http.StatusOK, spec.EngineBackedUp{Contract: spec.ContractVersion, Backups: b.Backup(r.Context(), m.Folder, m.Keep)})
	})
}
