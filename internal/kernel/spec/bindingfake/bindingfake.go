// Package bindingfake is a fleet's bindings in memory, for tests.
package bindingfake

import (
	"context"
	"fmt"
	"sort"
	"sync"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// Bindings is spec.BindingRows in memory, safe for goroutines. Its zero
// value holds nothing; a binding missing what the store would refuse it for
// is spec.ErrRefusedRow, as the store's.
type Bindings struct {
	mu   sync.Mutex
	rows map[[2]string]spec.Binding
	err  error
	// within is the least time a write was given, where one had a
	// deadline (Within).
	within *time.Duration
}

var _ spec.BindingRows = (*Bindings)(nil)

// Break has every later call answer err, as an Engine that is down or a
// row that can't be read does; nil mends it.
func (f *Bindings) Break(err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.err = err
}

// PutBinding keeps b in place of its agent's row.
func (f *Bindings) PutBinding(ctx context.Context, b spec.Binding) error {
	f.mu.Lock()
	f.given(ctx)
	f.mu.Unlock()
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return f.err
	}
	if b.Project == "" || b.Agent == "" || b.SessionID == "" || b.At.IsZero() {
		return fmt.Errorf("%w: a binding names its fleet, agent, session and time: %+v", spec.ErrRefusedRow, b)
	}
	b.At, b.Schema = b.At.UTC(), 2
	if f.rows == nil {
		f.rows = map[[2]string]spec.Binding{}
	}
	f.rows[[2]string{b.Project, b.Agent}] = b
	return nil
}

// Binding is agent's binding in project, spec.ErrNoBinding where it has
// none.
func (f *Bindings) Binding(_ context.Context, project, agent string) (spec.Binding, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return spec.Binding{}, f.err
	}
	b, ok := f.rows[[2]string{project, agent}]
	if !ok {
		return spec.Binding{}, spec.ErrNoBinding
	}
	return b, nil
}

// MoveBinding gives from's binding to to: nothing to do where from has
// none, refused where to has one.
func (f *Bindings) MoveBinding(_ context.Context, project, from, to string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return f.err
	}
	b, ok := f.rows[[2]string{project, from}]
	if !ok {
		return nil
	}
	if _, taken := f.rows[[2]string{project, to}]; taken {
		return fmt.Errorf("%w: %s has a binding already", spec.ErrRefusedRow, to)
	}
	delete(f.rows, [2]string{project, from})
	b.Agent = to
	f.rows[[2]string{project, to}] = b
	return nil
}

// ByState is a fleet's bindings for each state folder, each held in this
// process, for a test's program as the binary reaches the Engine's. Its
// zero value holds none.
type ByState struct {
	mu   sync.Mutex
	held map[string]*Bindings
}

// Rows is the bindings under state, made where there are none.
func (s *ByState) Rows(state string) (spec.BindingRows, error) { return s.Of(state), nil }

// Of is the bindings under state, made where there are none.
func (s *ByState) Of(state string) *Bindings {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.held == nil {
		s.held = map[string]*Bindings{}
	}
	if s.held[state] == nil {
		s.held[state] = &Bindings{}
	}
	return s.held[state]
}

// given notes the time ctx gives a write; f.mu is held.
func (f *Bindings) given(ctx context.Context) {
	dl, ok := ctx.Deadline()
	if !ok {
		return
	}
	if d := time.Until(dl); f.within == nil || d < *f.within {
		f.within = &d
	}
}

// Within is the least time any write was given before its deadline, false
// where no write had one.
func (f *Bindings) Within() (time.Duration, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.within == nil {
		return 0, false
	}
	return *f.within, true
}

var _ spec.BindingLister = (*Bindings)(nil)

// Bindings is every binding of project, by agent.
func (f *Bindings) Bindings(_ context.Context, project string) ([]spec.Binding, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return nil, f.err
	}
	var out []spec.Binding
	for k, b := range f.rows {
		if k[0] == project {
			out = append(out, b)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Agent < out[j].Agent })
	return out, nil
}
