// Package heldfake is a Host's held starts in memory, for tests.
package heldfake

import (
	"cmp"
	"context"
	"slices"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// Queue is a Host's held starts in memory, spec.EngineHostQueue, for
// one goroutine at a time. Its zero value holds nothing. Queue says, by
// agent, whether the fleet's queue row was last marked held or done. Down
// is what every call answers where it is set.
type Queue struct {
	rows  []spec.HostQueued
	Queue map[string]string
	Down  error
}

var _ spec.EngineHostQueue = (*Queue)(nil)

// HoldStart is spec.HostQueue's.
func (f *Queue) HoldStart(_ context.Context, q spec.HostQueued) error {
	if f.Down != nil {
		return f.Down
	}
	if at := f.at(q.Project, q.Machine, q.Agent); at >= 0 {
		q.Since = f.rows[at].Since
		f.rows[at] = q
		return nil
	}
	f.rows = append(f.rows, q)
	return nil
}

// HeldStarts is spec.HostQueue's.
func (f *Queue) HeldStarts(_ context.Context, project, machine string) ([]spec.HostQueued, error) {
	var out []spec.HostQueued
	for _, r := range f.rows {
		if r.Project == project && r.Machine == machine {
			out = append(out, r)
		}
	}
	slices.SortFunc(out, func(a, b spec.HostQueued) int {
		return cmp.Or(a.Since.Compare(b.Since), cmp.Compare(a.Agent, b.Agent))
	})
	return out, f.Down
}

// DropStart is spec.HostQueue's.
func (f *Queue) DropStart(_ context.Context, project, machine, agent string) error {
	if f.Down != nil {
		return f.Down
	}
	if at := f.at(project, machine, agent); at >= 0 {
		f.rows = slices.Delete(f.rows, at, at+1)
	}
	return nil
}

// HoldQueued is spec.HeldQueue's.
func (f *Queue) HoldQueued(_ context.Context, _, agent, _ string) error {
	return f.mark(agent, spec.QueueHeld)
}

// DoneQueued is spec.HeldQueue's.
func (f *Queue) DoneQueued(_ context.Context, _, agent string) error {
	return f.mark(agent, spec.QueueDone)
}

func (f *Queue) mark(agent, state string) error {
	if f.Down != nil {
		return f.Down
	}
	if f.Queue == nil {
		f.Queue = map[string]string{}
	}
	f.Queue[agent] = state
	return nil
}

func (f *Queue) at(project, machine, agent string) int {
	return slices.IndexFunc(f.rows, func(r spec.HostQueued) bool {
		return r.Project == project && r.Machine == machine && r.Agent == agent
	})
}
