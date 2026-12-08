package state

import "github.com/birdtable/skein/internal/domain/state/contract"

// Rules answers contract.Rules from this package's table, for the domains
// that ask without importing it; cmd/skein hands it to them.
type Rules struct{}

var _ contract.Rules = Rules{}

// Past is the package's Past.
func (Rules) Past(h *HookReading) (Derived, bool) { return Past(h) }

// Outside is the package's Outside.
func (Rules) Outside(hs []Holder, own int) string { return Outside(hs, own) }

// Others is the package's Others.
func (Rules) Others(hs []Holder, pid int, ownGone bool) []Holder { return Others(hs, pid, ownGone) }
