package state

import "github.com/birdtable/skein/internal/domain/state/contract"

// Need is contract's Need: the needs are there, so the Orchestrator's report
// and notices read them without this package, and these names stay so its
// callers read as they did.
type Need = contract.Need

// The needs.
const (
	NeedPermission = contract.NeedPermission
	NeedQuestion   = contract.NeedQuestion
	NeedLogin      = contract.NeedLogin
	NeedStandDown  = contract.NeedStandDown
)

// PermissionWaits are contract's.
var PermissionWaits = contract.PermissionWaits //nolint:gochecknoglobals // a table, read only, as contract's

// NeedFor is contract's NeedFor, the one rule of what needs a person.
func NeedFor(a contract.Seen) (Need, bool) { return contract.NeedFor(a) }
