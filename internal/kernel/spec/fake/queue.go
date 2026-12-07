package fake

import (
	"cmp"
	"context"
	"slices"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// Queue is a fleet's queue and timers in memory, spec.QueueRows and the
// timers' put, for one goroutine at a time. Its zero value holds nothing.
type Queue struct {
	rows   map[string][]spec.Queued
	timers map[string]map[string]spec.Timer
}

var _ spec.QueueRows = (*Queue)(nil)

// PutQueued is spec.QueueRows'.
func (f *Queue) PutQueued(_ context.Context, q spec.Queued) error {
	if f.rows == nil {
		f.rows = map[string][]spec.Queued{}
	}
	rows := f.rows[q.Project]
	at := slices.IndexFunc(rows, func(r spec.Queued) bool {
		if q.Seq != 0 {
			return r.Seq == q.Seq
		}
		return r.Agent == q.Agent && r.Action == q.Action && r.State != spec.QueueDone
	})
	open := at >= 0 && rows[at].State != spec.QueueDone
	switch {
	case q.Seq != 0:
	case open:
		q.Seq, q.CreatedAt = rows[at].Seq, rows[at].CreatedAt
	case q.State == spec.QueueDone:
		return nil
	default:
		q.Seq = 1
		for _, r := range rows {
			q.Seq = max(q.Seq, r.Seq+1)
		}
	}
	if open && rows[at].State == spec.QueueHeld && q.State == spec.QueueWaiting {
		q.State, q.Machine = spec.QueueHeld, rows[at].Machine
	}
	if at >= 0 {
		rows[at] = q
	} else {
		rows = append(rows, q)
	}
	slices.SortFunc(rows, func(a, b spec.Queued) int { return cmp.Compare(a.Seq, b.Seq) })
	f.rows[q.Project] = rows
	return nil
}

// Queued is spec.QueueRows'.
func (f *Queue) Queued(_ context.Context, project string) ([]spec.Queued, error) {
	var out []spec.Queued
	for _, r := range f.rows[project] {
		if r.State != spec.QueueDone {
			out = append(out, r)
		}
	}
	return out, nil
}

// PutTimer sets t, in place of the fleet's timer of its name.
func (f *Queue) PutTimer(_ context.Context, t spec.Timer) error {
	if f.timers == nil {
		f.timers = map[string]map[string]spec.Timer{}
	}
	if f.timers[t.Project] == nil {
		f.timers[t.Project] = map[string]spec.Timer{}
	}
	f.timers[t.Project][t.Name] = t
	return nil
}

// Timer is project's timer name as last set, and whether one was.
func (f *Queue) Timer(project, name string) (spec.Timer, bool) {
	t, ok := f.timers[project][name]
	return t, ok
}
