package socket

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// Streams serves s as JSON lines: first spec.DatabaseStreamOpen, then a
// spec.Moved for each commit after the cursor ?run= and ?seq= name (none is
// from now), each line sent as it is written, until the caller hangs up or
// the stream stops. A cursor it can't read is refused (400), and a stream
// that can't be followed, as while the program stops, is 503.
func Streams(s spec.EngineStream) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		after, err := cursorOf(r)
		if err != nil {
			say(w, http.StatusBadRequest, spec.DatabaseProgramRefusal{Error: err.Error()})
			return
		}
		moved, err := s.Follow(r.Context(), after)
		if err != nil {
			say(w, http.StatusServiceUnavailable, spec.DatabaseProgramRefusal{Error: err.Error()})
			return
		}
		w.Header().Set("Content-Type", "application/x-ndjson")
		w.WriteHeader(http.StatusOK)
		enc, flush := json.NewEncoder(w), http.NewResponseController(w)
		if enc.Encode(spec.DatabaseStreamOpen{Version: spec.DatabaseMessagesVersion}) != nil || flush.Flush() != nil {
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
