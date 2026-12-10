package bound

import (
	"context"
	"errors"
	"sync"

	"github.com/birdtable/skein/internal/kernel/paths"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// ErrNoList is launch rows that cannot list a fleet's instances.
var ErrNoList = errors.New("these launch rows cannot list a fleet's instances")

// A Round is what one read of a fleet takes of the Engine's rows, each on
// its first use: the bindings of every agent in one call (Bindings) and the
// fleet's instances in one, asked only when a running name the roster does
// not declare asks for one. A round's calls to the Engine do not grow with
// the roster.
type Round struct {
	Bindings *Cache

	d         paths.Dirs
	project   string
	load      func(ctx context.Context, d paths.Dirs, project string) (map[string]spec.Instance, error)
	once      sync.Once
	instances map[string]spec.Instance
}

// NewRound is a round over project's rows under d, its instances listed by
// load.
func NewRound(d paths.Dirs, project string, load func(context.Context, paths.Dirs, string) (map[string]spec.Instance, error)) *Round {
	return &Round{Bindings: NewCache(d, project), d: d, project: project, load: load}
}

// Within is ctx with the round's bindings under it: every read made with it
// asks the Engine once.
func (r *Round) Within(ctx context.Context) context.Context { return WithCache(ctx, r.Bindings) }

// Instance is what run kept of the throwaway name, from the one list the
// round reads: the zero Instance where the list has none of it or could not
// be read, the kind's alone, as a failed read of one always was.
func (r *Round) Instance(ctx context.Context, name string) spec.Instance {
	r.once.Do(func() {
		if got, err := r.load(ctx, r.d, r.project); err == nil {
			r.instances = got
		}
	})
	return r.instances[name]
}

// Instances is every instance rows hold for project, by name: an error where
// rows cannot list them.
func Instances(ctx context.Context, rows spec.LaunchRows, project string) (map[string]spec.Instance, error) {
	l, ok := rows.(spec.InstanceLister)
	if !ok {
		return nil, ErrNoList
	}
	got, err := l.Instances(ctx, project)
	out := make(map[string]spec.Instance, len(got))
	for _, in := range got {
		out[in.Name] = in
	}
	return out, err
}
