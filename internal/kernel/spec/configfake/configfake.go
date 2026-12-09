// Package configfake is a fleet's kept configs in memory, for tests.
package configfake

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// key is a config's place: its fleet, agent, kind and key.
type key struct{ project, agent, kind, key string }

// Configs is spec.ConfigRows in memory, safe for goroutines. Its zero value
// holds nothing; a config missing what the store would refuse it for is
// spec.ErrRefusedRow, as the store's.
type Configs struct {
	mu      sync.Mutex
	rows    map[key]spec.ConfigRow
	started map[[2]string]spec.ConfigRow
	err     error
	// within is the least time a write was given, where one had a
	// deadline (Within).
	within *time.Duration
}

var _ spec.ConfigRows = (*Configs)(nil)

// Break has every later call answer err, as an Engine that is down or a
// row that can't be read does; nil mends it.
func (f *Configs) Break(err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.err = err
}

// PutConfig keeps c, and where it is Started marks it its agent's last.
func (f *Configs) PutConfig(ctx context.Context, c spec.ConfigRow) error {
	f.mu.Lock()
	f.given(ctx)
	f.mu.Unlock()
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return f.err
	}
	if c.Project == "" || c.Agent == "" || c.Key == "" || len(c.Body) == 0 || c.At.IsZero() || (c.Kind != spec.ConfigEffective && c.Kind != spec.ConfigVersion) ||
		(c.Started && c.Kind != spec.ConfigEffective) {
		return fmt.Errorf("%w: a config names its fleet, agent, kind, key, body and time: %s %s %q %q", spec.ErrRefusedRow, c.Project, c.Agent, c.Kind, c.Key)
	}
	if f.rows == nil {
		f.rows, f.started = map[key]spec.ConfigRow{}, map[[2]string]spec.ConfigRow{}
	}
	c.At, c.Body, c.Flags = c.At.UTC(), slices.Clone(c.Body), slices.Clone(c.Flags)
	kept := c
	kept.Started, kept.Flags = false, nil
	f.rows[key{c.Project, c.Agent, c.Kind, c.Key}] = kept
	if c.Started {
		f.started[[2]string{c.Project, c.Agent}] = c
	}
	return nil
}

// Config is agent's config of kind under k, spec.ErrNoConfig where there
// is none.
func (f *Configs) Config(_ context.Context, project, agent, kind, k string) (spec.ConfigRow, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return spec.ConfigRow{}, f.err
	}
	c, ok := f.rows[key{project, agent, kind, k}]
	if !ok {
		return spec.ConfigRow{}, spec.ErrNoConfig
	}
	return c, nil
}

// StartedConfig is the config agent was last started with, spec.ErrNoConfig
// where none.
func (f *Configs) StartedConfig(_ context.Context, project, agent string) (spec.ConfigRow, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return spec.ConfigRow{}, f.err
	}
	c, ok := f.started[[2]string{project, agent}]
	if !ok {
		return spec.ConfigRow{}, spec.ErrNoConfig
	}
	return c, nil
}

// MoveConfigs gives every config of from to to: nothing to do where from has
// none, refused where to has any.
func (f *Configs) MoveConfigs(_ context.Context, project, from, to string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return f.err
	}
	for k := range f.rows {
		if k.project == project && k.agent == to {
			return fmt.Errorf("%w: %s has configs already", spec.ErrRefusedRow, to)
		}
	}
	if _, ok := f.started[[2]string{project, to}]; ok {
		return fmt.Errorf("%w: %s has configs already", spec.ErrRefusedRow, to)
	}
	for k, c := range f.rows {
		if k.project == project && k.agent == from {
			delete(f.rows, k)
			c.Agent, k.agent = to, to
			f.rows[k] = c
		}
	}
	if c, ok := f.started[[2]string{project, from}]; ok {
		delete(f.started, [2]string{project, from})
		c.Agent = to
		f.started[[2]string{project, to}] = c
	}
	return nil
}

// Kept is every config of kind held, in key order, for a test to look
// through.
func (f *Configs) Kept(kind string) []spec.ConfigRow {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []spec.ConfigRow
	for k, c := range f.rows {
		if k.kind == kind {
			out = append(out, c)
		}
	}
	slices.SortFunc(out, func(a, b spec.ConfigRow) int { return strings.Compare(a.Key, b.Key) })
	return out
}

// ByState is a fleet's configs for each state folder, each held in this
// process, for a test's program as the binary reaches the Engine's. Its zero
// value holds none.
type ByState struct {
	mu   sync.Mutex
	held map[string]*Configs
}

// Rows is the configs under state, made where there are none.
func (s *ByState) Rows(state string) (spec.ConfigRows, error) { return s.Of(state), nil }

// Of is the configs under state, made where there are none.
func (s *ByState) Of(state string) *Configs {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.held == nil {
		s.held = map[string]*Configs{}
	}
	if s.held[state] == nil {
		s.held[state] = &Configs{}
	}
	return s.held[state]
}

// given notes the time ctx gives a write; f.mu is held.
func (f *Configs) given(ctx context.Context) {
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
func (f *Configs) Within() (time.Duration, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.within == nil {
		return 0, false
	}
	return *f.within, true
}
