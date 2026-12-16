package spec

import (
	"context"
	"fmt"
	"sync"
	"time"
)

// A ProjectEntry is one project the machine knows: its name, its roster's
// full path and when it was registered, a row of the record's projects.
type ProjectEntry struct {
	Name       string    `json:"name"`
	File       string    `json:"file"`
	Registered time.Time `json:"registered"`
}

// ProjectRows is the machine's registry of projects, kept in the machine's
// database by its one writer. Projects is every entry by name, none where
// nothing was registered; PutProject writes e over the row of its name;
// ForgetProject drops the row of name and says whether it was there.
type ProjectRows interface {
	Projects(ctx context.Context) ([]ProjectEntry, error)
	PutProject(ctx context.Context, e ProjectEntry) error
	ForgetProject(ctx context.Context, name string) (bool, error)
}

// The socket's calls on the registry.
const (
	EngineProjectsPath      = "/projects/read"
	EnginePutProjectPath    = "/projects/put"
	EngineForgetProjectPath = "/projects/forget"
)

// EngineProjectsAsk asks for every project the machine knows.
type EngineProjectsAsk struct {
	Contract int `json:"contract"`
}

// EngineProjects answers EngineProjectsAsk: the entries, by name.
type EngineProjects struct {
	Contract int            `json:"contract"`
	Projects []ProjectEntry `json:"projects"`
}

// EnginePutProject writes Project.
type EnginePutProject struct {
	Contract int          `json:"contract"`
	Project  ProjectEntry `json:"project"`
}

// EngineForgetProject drops the project Name.
type EngineForgetProject struct {
	Contract int    `json:"contract"`
	Name     string `json:"name"`
}

// EngineForgot answers EngineForgetProject: whether the project was there.
type EngineForgot struct {
	Contract int  `json:"contract"`
	Gone     bool `json:"gone"`
}

var (
	projectRowsMu sync.Mutex                     //nolint:gochecknoglobals // the registry, as seam does for the rest
	projectRowsAt func(state string) ProjectRows //nolint:gochecknoglobals // the registry, as seam does for the rest
	projectRowsIn = map[string]ProjectRows{}     //nolint:gochecknoglobals // the registries held in process, by state folder
)

// HoldProjectRows has rows answer as the registry under the state folder
// state alone, ahead of what RegisterProjectRows wired, until
// LetGoProjectRows lets it go or another is held in its place: the Engine's
// own machine database, while it is open. Any other state folder's
// registry is what was wired.
func HoldProjectRows(state string, rows ProjectRows) {
	projectRowsMu.Lock()
	defer projectRowsMu.Unlock()
	projectRowsIn[state] = rows
}

// LetGoProjectRows lets go what HoldProjectRows held under state.
func LetGoProjectRows(state string) {
	projectRowsMu.Lock()
	defer projectRowsMu.Unlock()
	delete(projectRowsIn, state)
}

// RegisterProjectRows wires at as the build's way to the machine's
// registry of projects, by the state folder, and returns a function that
// puts back what was wired before, for a test's cleanup. A build wires once.
func RegisterProjectRows(at func(state string) ProjectRows) (restore func()) {
	projectRowsMu.Lock()
	defer projectRowsMu.Unlock()
	prev := projectRowsAt
	projectRowsAt = at
	return func() {
		projectRowsMu.Lock()
		defer projectRowsMu.Unlock()
		projectRowsAt = prev
	}
}

// WiredProjectRows is the registry under the state folder state, or
// ErrNotRegistered naming it.
func WiredProjectRows(state string) (ProjectRows, error) {
	projectRowsMu.Lock()
	defer projectRowsMu.Unlock()
	if rows, ok := projectRowsIn[state]; ok {
		return rows, nil
	}
	if projectRowsAt == nil {
		return nil, fmt.Errorf("the registry of projects: %w", ErrNotRegistered)
	}
	return projectRowsAt(state), nil
}
