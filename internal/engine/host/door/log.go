package door

import (
	"net/http"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// A Logger reads the end of the engine's own log, its last n lines.
type Logger interface {
	LogTail(n int) ([]string, error)
}

// logRoute adds the read of the log to mux, where k keeps one.
func logRoute(mux *http.ServeMux, k Keeper) {
	l, ok := k.(Logger)
	if !ok {
		return
	}
	mux.HandleFunc("GET "+spec.EngineLogPath, func(w http.ResponseWriter, _ *http.Request) {
		lines, err := l.LogTail(spec.EngineLogLines)
		if err != nil {
			refuse(w, http.StatusInternalServerError, err)
			return
		}
		answer(w, http.StatusOK, spec.EngineLog{Contract: spec.ContractVersion, Lines: lines})
	})
}
