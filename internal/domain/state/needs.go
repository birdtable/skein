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

// NeedOf is contract's NeedOf.
func NeedOf(s contract.State, waitingFor string) (Need, bool) { return contract.NeedOf(s, waitingFor) }
