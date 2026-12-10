package door

import (
	"context"
	"net/http"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// The notices' paths: a row added, a row written over, and the read of a
// fleet's open rows.
const (
	NoticeAddPath = spec.EngineNoticeAddPath
	NoticePutPath = spec.EngineNoticePutPath
	NoticesPath   = spec.EngineNoticesPath
)

// noticeRoutes adds the notices' calls to mux, reaching k: a second row on
// a key is refused with 409, as a roster held elsewhere is.
func noticeRoutes(mux *http.ServeMux, k Keeper) {
	head := func(m *spec.EngineNotice) (*int, string) { return &m.Contract, m.Notice.Project }
	write(mux, k, NoticeAddPath, head, func(ctx context.Context, r Rows, m *spec.EngineNotice) error {
		return r.AddNotice(ctx, m.Notice)
	})
	write(mux, k, NoticePutPath, head, func(ctx context.Context, r Rows, m *spec.EngineNotice) error {
		return r.PutNotice(ctx, m.Notice)
	})
	mux.HandleFunc("POST "+NoticesPath, func(w http.ResponseWriter, r *http.Request) {
		var m spec.EngineNoticesAsk
		if !read(w, r, &m, &m.Contract) {
			return
		}
		rows, err := k.Rows(r.Context(), m.Project)
		var open []spec.Notice
		if err == nil {
			open, err = rows.OpenNotices(r.Context(), m.Project)
		}
		if err != nil {
			refused(w, err)
			return
		}
		answer(w, http.StatusOK, spec.EngineNotices{Contract: spec.DoorVersion, Notices: open})
	})
}
