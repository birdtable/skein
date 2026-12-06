package hook

import "github.com/birdtable/skein/internal/domain/guard"

// verdictOf is a guard's decision as the hook records and prints it.
func verdictOf(v guard.Decision) verdict {
	return verdict{deny: v.Deny, held: v.Held, reason: v.Reason}
}
