package contract

import (
	"testing"

	"github.com/birdtable/skein/internal/adapters/identity/osuser"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// Each Identity keeps the port: today osuser, one machine's OS accounts.
//
// What it costs when this fails: an approval or a write is recorded under
// nobody, or under -1, which every Windows account reads as.
func TestIdentityContract(t *testing.T) {
	t.Parallel()
	t.Run("osuser", func(t *testing.T) {
		t.Parallel()
		Identity(t, func(*testing.T) IdentityCase {
			return IdentityCase{Identity: osuser.New(func(string) []spec.Role { return []spec.Role{"person"} })}
		})
	})
}
