package spec

import "testing"

// Fakes that fill the three slots, held to the interfaces at compile time: a method dropped,
// renamed or retyped in section 5's signatures stops the package building under test.
type fakePlacer struct{}

func (fakePlacer) Place(_ Run, ms []Host) Host { return ms[0] }

type fakeIdentity struct{}

func (fakeIdentity) Verify(Token) (Principal, error)    { return Principal{}, nil }
func (fakeIdentity) DeviceSignIn(string) (Token, error) { return "", nil }
func (fakeIdentity) Roles(p Principal) []Role           { return p.Roles }
func (fakeIdentity) Current() Principal                 { return Principal{ID: "me"} }

type fakeSigner struct{}

func (fakeSigner) Sign(Statement) (Signature, error) { return Signature("s"), nil }
func (fakeSigner) Verify(Statement, Signature) error { return nil }
func (fakeSigner) KeyID() string                     { return "k" }

var (
	_ Placer   = fakePlacer{}
	_ Identity = fakeIdentity{}
	_ Signer   = fakeSigner{}
)

func TestThePlacerIdentityAndSignerSlotsAreDeclared(t *testing.T) {
	t.Parallel()
	if got := (fakePlacer{}).Place(Run{}, []Host{{Name: "box"}}); got.Name != "box" {
		t.Errorf("placed on %q", got.Name)
	}
	if (fakeIdentity{}).Current().ID != "me" {
		t.Error("the current principal is not the fake's")
	}
	if (fakeSigner{}).KeyID() != "k" {
		t.Error("the key id is not the fake's")
	}
}
