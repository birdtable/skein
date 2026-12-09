package door

// The calls on the machine's registry of projects, which its database
// keeps, so no fleet needs to be owned for them: the read, a project kept
// and a project forgotten.

import (
	"context"
	"net/http"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// projectRoutes adds the registry's three calls to mux, reaching k's.
func projectRoutes(mux *http.ServeMux, k Keeper) {
	inMachine(mux, k.ProjectRows, spec.EngineProjectsPath, func(m *spec.EngineProjectsAsk) *int { return &m.Contract },
		func(ctx context.Context, p spec.ProjectRows, _ *spec.EngineProjectsAsk) (any, error) {
			got, err := p.Projects(ctx)
			if got == nil {
				got = []spec.ProjectEntry{}
			}
			return spec.EngineProjects{Contract: spec.DoorVersion, Projects: got}, err
		})
	inMachine(mux, k.ProjectRows, spec.EnginePutProjectPath, func(m *spec.EnginePutProject) *int { return &m.Contract },
		func(ctx context.Context, p spec.ProjectRows, m *spec.EnginePutProject) (any, error) {
			return spec.EngineDone{Contract: spec.DoorVersion}, p.PutProject(ctx, m.Project)
		})
	inMachine(mux, k.ProjectRows, spec.EngineForgetProjectPath, func(m *spec.EngineForgetProject) *int { return &m.Contract },
		func(ctx context.Context, p spec.ProjectRows, m *spec.EngineForgetProject) (any, error) {
			gone, err := p.ForgetProject(ctx, m.Name)
			return spec.EngineForgot{Contract: spec.DoorVersion, Gone: gone}, err
		})
}
