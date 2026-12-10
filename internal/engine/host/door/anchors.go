package door

// A fleet's anchors: the state a worker's round reads before it sends, the
// row it writes after, and every anchor and gap, as skein verify lists them.

import (
	"context"
	"net/http"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// anchorRoutes adds the anchors' reads and write to mux, the fleets k owns.
func anchorRoutes(mux *http.ServeMux, k Keeper) {
	read := func(path string, get func(context.Context, Rows, string) (any, error)) {
		mux.HandleFunc("GET "+path, func(w http.ResponseWriter, r *http.Request) {
			q := r.URL.Query()
			rows, err := k.Rows(r.Context(), q.Get("fleet"))
			var out any
			if err == nil {
				out, err = get(r.Context(), rows, q.Get("machine"))
			}
			if err != nil {
				refused(w, err)
				return
			}
			answer(w, http.StatusOK, out)
		})
	}
	read(spec.EngineAnchorStatePath, anchorState)
	read(spec.EngineAnchorsPath, anchorList)
	write(mux, k, spec.EngineAnchorPath, func(m *spec.EngineAnchor) (*int, string) { return &m.Contract, m.Project },
		func(ctx context.Context, r Rows, m *spec.EngineAnchor) error { return r.PutAnchor(ctx, m.Anchor.Row()) })
}

// anchorState is machine's chain head and newest anchors row, as the socket
// carries them.
func anchorState(ctx context.Context, r Rows, machine string) (any, error) {
	s, err := r.AnchorState(ctx, machine)
	if err != nil {
		return nil, err
	}
	out := spec.EngineAnchorState{Contract: spec.DoorVersion, Seq: s.Head.Seq, Hash: s.Head.Hash}
	if s.Last != nil {
		last := spec.AnchorMessage(*s.Last)
		out.Last = &last
	}
	return out, nil
}

// anchorList is machine's anchors and gaps, as the socket carries them.
func anchorList(ctx context.Context, r Rows, machine string) (any, error) {
	rows, err := r.Anchors(ctx, machine)
	if err != nil {
		return nil, err
	}
	out := spec.EngineAnchorList{Contract: spec.DoorVersion, Anchors: []spec.EngineAnchorRow{}}
	for _, row := range rows {
		out.Anchors = append(out.Anchors, spec.AnchorMessage(row))
	}
	return out, nil
}
