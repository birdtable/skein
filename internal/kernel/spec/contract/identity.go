package contract

// The Identity slot's suite: who is acting, by an account that is a
// string and never -1, and nobody holding no role.

import (
	"errors"
	"slices"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// An IdentityCase is an Identity, and whether it signs people in with
// tokens: one that does not refuses a token with errors.ErrUnsupported.
type IdentityCase struct {
	Identity spec.Identity
	Tokens   bool
}

// Identity checks spec.Identity: Current is somebody, with an account
// that is a string and never -1, and its roles are the ones Roles gives;
// nobody, the zero Principal, holds no role; an Identity with no tokens
// refuses one by name and never answers a principal for it.
func Identity(t *testing.T, factory func(*testing.T) IdentityCase) {
	t.Helper()
	hold(t, factory, []promise[IdentityCase]{
		{"Current is somebody, never -1", func(t *testing.T, c IdentityCase) {
			t.Helper()
			p := c.Identity.Current()
			if p.ID == "" || p.ID == "-1" || p.ID == "uid:-1" {
				t.Errorf("Current is %q", p.ID)
			}
		}},
		{"Current's roles are the ones Roles gives", func(t *testing.T, c IdentityCase) {
			t.Helper()
			p := c.Identity.Current()
			if rs := c.Identity.Roles(p); len(rs) == 0 || !slices.Equal(rs, p.Roles) {
				t.Errorf("Current holds %v, Roles gives %v", p.Roles, rs)
			}
		}},
		{"nobody holds no role", func(t *testing.T, c IdentityCase) {
			t.Helper()
			if rs := c.Identity.Roles(spec.Principal{}); len(rs) != 0 {
				t.Errorf("the zero Principal holds %v", rs)
			}
		}},
		{"a token it does not take is refused by name", func(t *testing.T, c IdentityCase) {
			t.Helper()
			if c.Tokens {
				return
			}
			if p, err := c.Identity.Verify("a-token"); !errors.Is(err, errors.ErrUnsupported) || p.ID != "" {
				t.Errorf("Verify: %+v, %v", p, err)
			}
			if tok, err := c.Identity.DeviceSignIn("github"); !errors.Is(err, errors.ErrUnsupported) || tok != "" {
				t.Errorf("DeviceSignIn: %q, %v", tok, err)
			}
		}},
	})
}
