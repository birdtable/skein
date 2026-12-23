package roster

import (
	"sync"
)

// memo is what a kept tree resolved: each name's Effective. A kept tree
// stands only while every file it was built from reads as it did
// (Fingerprint), so none goes stale under it.
type memo struct {
	mu sync.Mutex
	by map[string]Effective
}

// Once is t with each name resolved once: for a command that loaded t for
// itself, asks for every agent and ends.
func (t *Tree) Once() *Tree {
	if t.memo == nil {
		t.memo = &memo{by: map[string]Effective{}}
	}
	return t
}

// Peek is Resolve for a caller that only reads: on a kept tree it is the one
// kept, not a copy, so the caller changes none of its lists and tables, nor
// appends to one. An agent with a thousand denies is 200 KB to copy.
func (t *Tree) Peek(name string) (Effective, error) {
	if e, ok := t.resolved(name); ok {
		return e, nil
	}
	return t.Resolve(name)
}

// resolved is name's Effective as t resolved it before, and true, on a kept
// tree that has.
func (t *Tree) resolved(name string) (Effective, bool) {
	if t.memo == nil {
		return Effective{}, false
	}
	t.memo.mu.Lock()
	defer t.memo.mu.Unlock()
	e, ok := t.memo.by[name]
	return e, ok
}

// remember keeps e as name's on a kept tree, and is e as the caller's own:
// a copy, so no caller's change reaches the one kept.
func (t *Tree) remember(name string, e Effective) Effective {
	if t.memo == nil {
		return e
	}
	t.memo.mu.Lock()
	t.memo.by[name] = e
	t.memo.mu.Unlock()
	return e.Clone()
}
