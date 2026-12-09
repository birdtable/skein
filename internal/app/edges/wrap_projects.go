package edges

import (
	"context"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// WrapProjectRows returns a spec.ProjectRows that calls p through r, one
// edge event per call, its target the machine's registry.
func WrapProjectRows(p spec.ProjectRows, r *Recorder, l Link) (spec.ProjectRows, error) {
	if err := Register(l); err != nil {
		return nil, err
	}
	return projectEdge{p: p, r: r, adapter: l.Adapter}, nil
}

type projectEdge struct {
	p       spec.ProjectRows
	r       *Recorder
	adapter string
}

const projectsTarget = "projects"

// Projects is spec.ProjectRows', recorded.
func (w projectEdge) Projects(ctx context.Context) (out []spec.ProjectEntry, err error) {
	err = w.r.CallContext(ctx, w.adapter, "projects", projectsTarget, func() (Sent, error) {
		out, err = w.p.Projects(ctx)
		return Sent{}, err
	})
	return out, err
}

// PutProject is spec.ProjectRows', recorded.
func (w projectEdge) PutProject(ctx context.Context, e spec.ProjectEntry) error {
	return w.r.CallContext(ctx, w.adapter, "project-put", e.Name, func() (Sent, error) {
		return Sent{}, w.p.PutProject(ctx, e)
	})
}

// ForgetProject is spec.ProjectRows', recorded.
func (w projectEdge) ForgetProject(ctx context.Context, name string) (gone bool, err error) {
	err = w.r.CallContext(ctx, w.adapter, "project-forget", name, func() (Sent, error) {
		gone, err = w.p.ForgetProject(ctx, name)
		return Sent{}, err
	})
	return gone, err
}
