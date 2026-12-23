package config

import (
	"crypto/sha256"
	"encoding/hex"
	"sync"
)

// memo is what a kept tree resolved: each name's Effective, and each
// instruction file's digest, read once while the tree is kept. A kept tree
// stands only while every file it holds, its instruction files among them,
// reads as it did (Fingerprint), so neither can go stale under it.
type memo struct {
	mu      sync.Mutex
	by      map[string]Effective
	digests map[string]digest
}

// digest is one instruction file as a read found it: its sha256 and its
// size, or why it could not be read.
type digest struct {
	sum   string
	bytes int
	err   error
}

// keep marks t as a kept tree, shared by every caller of LoadKept: its
// Resolve and its instruction files' reads are kept from then on.
func (t *Tree) keep() {
	t.memo = &memo{by: map[string]Effective{}, digests: map[string]digest{}}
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

// digestOf is the instruction file at path: its sha256 and size, read once
// on a kept tree and on every call on any other.
func (t *Tree) digestOf(path string) digest {
	if t.memo != nil {
		t.memo.mu.Lock()
		d, ok := t.memo.digests[path]
		t.memo.mu.Unlock()
		if ok {
			return d
		}
	}
	var d digest
	b, err := t.reader.Read(path, MaxFile)
	if err != nil {
		d.err = err
	} else {
		sum := sha256.Sum256(b)
		d.sum, d.bytes = hex.EncodeToString(sum[:]), len(b)
	}
	if t.memo != nil {
		t.memo.mu.Lock()
		t.memo.digests[path] = d
		t.memo.mu.Unlock()
	}
	return d
}
