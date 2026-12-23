// Package projectfake is the machine's registry of projects in memory, for
// tests.
package projectfake

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// Projects is spec.ProjectRows in memory, safe for goroutines. Its zero
// value holds nothing; a project missing what the store would refuse it for
// is spec.ErrRefusedRow, as the store's. Down, when set, is the error every
// call ends on.
type Projects struct {
	Down error

	mu   sync.Mutex
	rows map[string]spec.ProjectEntry
}

var _ spec.ProjectRows = (*Projects)(nil)

var (
	statesMu sync.Mutex               //nolint:gochecknoglobals // the fakes by state folder: the registry's function takes no value to hold them
	states   = map[string]*Projects{} //nolint:gochecknoglobals // as statesMu
)

// of is the registry of state, made on its first use.
func of(state string) *Projects {
	statesMu.Lock()
	defer statesMu.Unlock()
	if states[state] == nil {
		states[state] = &Projects{}
	}
	return states[state]
}

// At is the registry of the Engine of state: one fake for a state folder,
// so tests with folders of their own never meet.
func At(state string) spec.ProjectRows { return of(state) }

// Wire registers At as the build's registry, put back as the test ends, and
// returns the registry of state, to seed and to read.
func Wire(t testing.TB, state string) *Projects {
	t.Helper()
	t.Cleanup(spec.RegisterProjectRows(At))
	return of(state)
}

// Add registers the fleet name, whose roster is at file, in the registry of
// state, as a command that ran before the test would have.
func Add(t testing.TB, state, name, file string) {
	t.Helper()
	if err := At(state).PutProject(t.Context(), spec.ProjectEntry{Name: name, File: file, Registered: time.Unix(1, 0).UTC()}); err != nil {
		t.Fatal(err)
	}
}

// Projects is every project, by name.
func (p *Projects) Projects(context.Context) ([]spec.ProjectEntry, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.Down != nil {
		return nil, p.Down
	}
	out := make([]spec.ProjectEntry, 0, len(p.rows))
	for _, e := range p.rows {
		out = append(out, e)
	}
	slices.SortFunc(out, func(a, b spec.ProjectEntry) int { return strings.Compare(a.Name, b.Name) })
	return out, nil
}

// PutProject is spec.ProjectRows'.
func (p *Projects) PutProject(_ context.Context, e spec.ProjectEntry) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.Down != nil {
		return p.Down
	}
	if e.Name == "" || !filepath.IsAbs(e.File) {
		return fmt.Errorf("%w: a fleet is kept by its name and its roster's full path, not %q and %q", spec.ErrRefusedRow, e.Name, e.File)
	}
	if p.rows == nil {
		p.rows = map[string]spec.ProjectEntry{}
	}
	p.rows[e.Name] = e
	return nil
}

// ForgetProject is spec.ProjectRows'.
func (p *Projects) ForgetProject(_ context.Context, name string) (bool, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.Down != nil {
		return false, p.Down
	}
	_, ok := p.rows[name]
	delete(p.rows, name)
	return ok, nil
}
