package door

import (
	"context"
	"fmt"
	"net/http"
	"path/filepath"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// An Exporter exports the database of the fleet it owns by fleet into a
// new folder name beside it, and answers what it wrote, once checked. A
// fleet not owned is ErrNotOwned.
type Exporter interface {
	Export(ctx context.Context, fleet, name string) (spec.EngineExported, error)
}

// exportRoute adds the export to mux, where k can make one: a name that is
// not one folder's, with no path in it, is refused.
func exportRoute(mux *http.ServeMux, k Keeper) {
	e, ok := k.(Exporter)
	if !ok {
		return
	}
	mux.HandleFunc("POST "+spec.EngineExportPath, func(w http.ResponseWriter, r *http.Request) {
		var m spec.EngineExport
		if !read(w, r, &m, &m.Contract) {
			return
		}
		if !ExportName(m.Name) {
			refuse(w, http.StatusBadRequest, fmt.Errorf("an export is named by one folder's name, with no path in it: got %q", m.Name))
			return
		}
		out, err := e.Export(r.Context(), m.Project, m.Name)
		if err != nil {
			refused(w, err)
			return
		}
		out.Contract = spec.ContractVersion
		answer(w, http.StatusOK, out)
	})
}

// ExportName is whether name can name an export: one folder's name, with
// no path in it.
func ExportName(name string) bool {
	return name != "" && name != "." && name == filepath.Base(name) && filepath.IsLocal(name)
}
