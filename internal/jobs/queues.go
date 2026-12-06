package jobs

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/machine"
)

// ErrSlotsUnread is a queue whose slots could not be read, as skein job
// lists them.
var ErrSlotsUnread = errors.New("slots could not be read")

// A Queue is one queue of slots as skein job lists it: a job's own, or a
// pool's, which its jobs share (#3419).
type Queue struct {
	Name   string
	Jobs   []string    // the pool's jobs, nil for a job's own queue
	Rule   machine.Job // whose slots and first the queue prints
	Status Status
	all    map[string]machine.Job
}

// Queues reads every queue of all, machine.toml's [jobs], once each, in
// the order of their first job's name, their slots in d's state folder.
func Queues(d paths.Dirs, all map[string]machine.Job) ([]Queue, error) {
	names := make([]string, 0, len(all))
	for n := range all {
		names = append(names, n)
	}
	slices.Sort(names)
	var out []Queue
	at := map[string]int{}
	for _, n := range names {
		j := all[n]
		q := j.Queue(n)
		if i, ok := at[q]; ok {
			out[i].Jobs = append(out[i].Jobs, n)
			continue
		}
		dir, err := Dir(d, q)
		if err != nil {
			return nil, err
		}
		st, err := Read(dir, j.Slots)
		if err != nil {
			return nil, fmt.Errorf("%s's %w: %w", q, ErrSlotsUnread, err)
		}
		e := Queue{Name: q, Rule: j, Status: st, all: all}
		if j.Pool != "" {
			e.Jobs = []string{n}
		}
		at[q] = len(out)
		out = append(out, e)
	}
	return out, nil
}

// Title is the queue's name, and a pool's jobs.
func (q Queue) Title() string {
	if len(q.Jobs) == 0 {
		return q.Name
	}
	return q.Name + " (pool of " + strings.Join(q.Jobs, ", ") + ")"
}

// Asked is the job h asked for in a pool's queue, as a prefix; "" outside
// a pool or for a holder that names none.
func (q Queue) Asked(h Holder) string {
	if len(q.Jobs) == 0 || h.Job == "" {
		return ""
	}
	return h.Job + ": "
}

// Why is why h waits where it does, by the first of the job it asked for,
// or of the queue's rule where it names none.
func (q Queue) Why(h Holder) string {
	if mine, ok := q.all[h.Job]; ok {
		return Why(mine, h)
	}
	return Why(q.Rule, h)
}

// Listing is skein job --json of qs: a key per job, each its queue's
// slots, and the pools by name where machine.toml has any (schema 1).
func Listing(qs []Queue) map[string]any {
	out, pools := map[string]Status{}, map[string][]string{}
	for _, q := range qs {
		if len(q.Jobs) == 0 {
			out[q.Name] = q.Status
			continue
		}
		pools[q.Name] = q.Jobs
		for _, n := range q.Jobs {
			out[n] = q.Status
		}
	}
	body := map[string]any{"schema": 1, "jobs": out}
	if len(pools) > 0 {
		body["pools"] = pools
	}
	return body
}

// Everyone is every holder and waiter of qs, in the order skein job lists
// them: whose leads it names (#3607).
func Everyone(qs []Queue) []Holder {
	var out []Holder
	for _, q := range qs {
		out = append(out, slices.Concat(q.Status.Holders, q.Status.Waiting)...)
	}
	return out
}
