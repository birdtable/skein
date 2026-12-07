package contract

import (
	"testing"

	"github.com/birdtable/skein/internal/adapters/identity/oidc"
	"github.com/birdtable/skein/internal/adapters/identity/osuser"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// Each Identity keeps the port: osuser, one machine's OS accounts, and
// oidc, the people an OpenID Connect provider signs in.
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
	t.Run("oidc", func(t *testing.T) {
		t.Parallel()
		Identity(t, func(*testing.T) IdentityCase {
			local := osuser.New(func(string) []spec.Role { return []spec.Role{"person"} })
			reviewer := func(string) []spec.Role { return []spec.Role{"reviewer"} }
			return IdentityCase{Identity: oidc.New(map[string]oidc.Provider{"acme": {Issuer: "https://issuer.example.com", ClientID: "skein"}}, local, reviewer, nil), Tokens: true}
		})
	})
}
