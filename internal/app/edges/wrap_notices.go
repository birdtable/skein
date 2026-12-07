package edges

import (
	"context"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// WrapNotices returns a spec.Notices that calls notices through r, one edge
// event per request, its target the fleet it names, and l, the engine
// door's row, registered in Linked; it is an error only where Register
// refuses l. It holds no state of its own and changes no argument and no
// result (7.7 rule 10).
func WrapNotices(notices spec.Notices, r *Recorder, l Link) (spec.Notices, error) {
	if err := Register(l); err != nil {
		return nil, err
	}
	return noticesEdge{notices: notices, r: r, adapter: l.Adapter}, nil
}

type noticesEdge struct {
	notices spec.Notices
	r       *Recorder
	adapter string
}

// AddNotice is spec.Notices' AddNotice, recorded.
func (w noticesEdge) AddNotice(ctx context.Context, n spec.Notice) error {
	return w.r.CallContext(ctx, w.adapter, "notice-add", n.Project, func() (Sent, error) {
		return Sent{}, w.notices.AddNotice(ctx, n)
	})
}

// PutNotice is spec.Notices' PutNotice, recorded.
func (w noticesEdge) PutNotice(ctx context.Context, n spec.Notice) error {
	return w.r.CallContext(ctx, w.adapter, "notice-put", n.Project, func() (Sent, error) {
		return Sent{}, w.notices.PutNotice(ctx, n)
	})
}

// OpenNotices is spec.Notices' OpenNotices, recorded.
func (w noticesEdge) OpenNotices(ctx context.Context, project string) ([]spec.Notice, error) {
	var out []spec.Notice
	err := w.r.CallContext(ctx, w.adapter, "notices", project, func() (Sent, error) {
		var err error
		out, err = w.notices.OpenNotices(ctx, project)
		return Sent{}, err
	})
	return out, err
}
