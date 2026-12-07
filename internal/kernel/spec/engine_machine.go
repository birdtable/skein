package spec

// The machine Command: one whose Fleet is "", which skein-engine applies to
// itself. Only a person's is applied, and only where the fleets it owns
// are the ones the person was shown (R1).

import (
	"crypto/sha256"
	"encoding/hex"
	"slices"
	"strings"
)

// EngineCommandStop is the machine Command that ends skein-engine with a
// clean exit, which the service manager does not start again.
const EngineCommandStop = "stop"

// EngineMachinePlan is the digest of a machine Command's plan: the names of
// the fleets the engine owns, in any order.
func EngineMachinePlan(fleets []EngineFleet) string {
	names := make([]string, 0, len(fleets))
	for _, f := range fleets {
		names = append(names, f.Name)
	}
	slices.Sort(names)
	sum := sha256.Sum256([]byte(strings.Join(names, "\n")))
	return hex.EncodeToString(sum[:])
}
