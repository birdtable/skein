package read

import "slices"

// The limits of the caches a Reader keeps, so a long-running view never
// grows without end. Each is far above what one machine holds: a worktree
// a running agent works in, a project the machine serves, a place its run
// logs live. Past it, the key written longest ago goes, and is read again
// when it is asked for.
const (
	gitLimit     = 1024
	trustLimit   = 1024
	phasesLimit  = 256
	fedLogsLimit = 256
)

// capped is a map of at most limit keys: a write of a new key past the
// limit drops the key written longest ago. The Reader's mu guards it.
type capped[V any] struct {
	limit int
	m     map[string]V
	order []string // the keys, the one written longest ago first
}

func newCapped[V any](limit int) capped[V] {
	return capped[V]{limit: limit, m: map[string]V{}}
}

func (c *capped[V]) get(k string) (V, bool) {
	v, ok := c.m[k]
	return v, ok
}

// put writes k, which is then the key written last.
func (c *capped[V]) put(k string, v V) {
	if _, ok := c.m[k]; ok {
		c.order = slices.DeleteFunc(c.order, func(o string) bool { return o == k })
	}
	if c.m == nil {
		c.m = map[string]V{}
	}
	c.m[k] = v
	c.order = append(c.order, k)
	for len(c.order) > c.limit {
		delete(c.m, c.order[0])
		c.order = c.order[1:]
	}
}

func (c *capped[V]) len() int { return len(c.m) }

// A cache is one of the Reader's caches, by its field's name.
type cache struct {
	name  string
	limit int
	len   func() int
}

// caches is every cache r keeps. A cache added to the Reader without a
// line here fails TestCachesAreBounded.
func (r *Reader) caches() []cache {
	return []cache{
		{"git", r.git.limit, r.git.len},
		{"trust", r.trust.limit, r.trust.len},
		{"phases", r.phases.limit, r.phases.len},
		{"fedLogs", r.fedLogs.limit, r.fedLogs.len},
	}
}
