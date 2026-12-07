package door

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// streamRoute adds the stream of commits to mux, where k follows them: GET
// EngineStreamPath, after the cursor ?run= and ?seq= name (none is from
// now), answered as JSON lines: first spec.EngineUp, the contract, then a
// spec.Moved for each commit, each line sent as it is written, until the
// caller hangs up or the engine stops. A cursor it can't read is refused
// (400), and a stream that can't be followed, as while the engine stops, is
// 503.
func streamRoute(mux *http.ServeMux, k Keeper) {
	s, ok := k.(spec.EngineStream)
	if !ok {
		return
	}
	mux.HandleFunc("GET "+spec.EngineStreamPath, func(w http.ResponseWriter, r *http.Request) {
		after, err := cursorOf(r)
		if err != nil {
			refuse(w, http.StatusBadRequest, err)
			return
		}
		moved, err := s.Follow(r.Context(), after)
		if err != nil {
			refuse(w, http.StatusServiceUnavailable, err)
			return
		}
		w.Header().Set("Content-Type", "application/x-ndjson")
		w.WriteHeader(http.StatusOK)
		enc, flush := json.NewEncoder(w), http.NewResponseController(w)
		if enc.Encode(spec.EngineUp{Contract: spec.ContractVersion}) != nil || flush.Flush() != nil {
			return
		}
		for m := range moved {
			if enc.Encode(m) != nil || flush.Flush() != nil {
				return // the caller hung up: r's context ends, and with it moved
			}
		}
	})
}

// cursorOf is the cursor r's query names: run and seq both, or neither.
func cursorOf(r *http.Request) (spec.StreamCursor, error) {
	q := r.URL.Query()
	run, seq := q.Get("run"), q.Get("seq")
	if run == "" && seq == "" {
		return spec.StreamCursor{}, nil
	}
	n, err := strconv.ParseInt(seq, 10, 64)
	if run == "" || err != nil || n < 0 {
		return spec.StreamCursor{}, fmt.Errorf("a stream's cursor is a run and a count of 0 or more: got run %q and seq %q", run, seq)
	}
	return spec.StreamCursor{Run: run, Seq: n}, nil
}
