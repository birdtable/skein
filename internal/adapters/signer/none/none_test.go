package none

import (
	"crypto/hmac"
	"crypto/sha256"
	"errors"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/spec/contract"
)

// keyed is a signer with a made-up key, the suite's other signer: the none
// signer is held to the promise that is its own, and this one to the rest.
type keyed struct{}

func (k keyed) Sign(s spec.Statement) (spec.Signature, error) {
	m := hmac.New(sha256.New, []byte("a made-up key, not a secret"))
	m.Write(s)
	return m.Sum(nil), nil
}

func (k keyed) Verify(s spec.Statement, sig spec.Signature) error {
	want, _ := k.Sign(s)
	if !hmac.Equal(want, sig) {
		return errors.New("the signature is not this key's for the statement")
	}
	return nil
}

func (keyed) KeyID() string { return "made-up-key-1" }

// The none signer passes the Signer contract: its signature never verifies.
func TestNonePassesTheSignerContract(t *testing.T) {
	t.Parallel()
	contract.Signer(t, func(*testing.T) contract.SignerCase {
		return contract.SignerCase{
			Signer:    keyed{},
			Statement: spec.Statement(`{"tree":"t-1","verdict":"pass"}`),
			Other:     spec.Statement(`{"tree":"t-1","verdict":"fail"}`),
			None:      Signer{},
		}
	})
}

// Unsigned is never valid: Verify of anything is ErrUnsigned, the signature
// none's own included, so a caller cannot take it for success.
func TestVerifyOfAnythingIsUnsigned(t *testing.T) {
	t.Parallel()
	own, err := Signer{}.Sign(spec.Statement("s"))
	if err != nil {
		t.Fatal(err)
	}
	for name, sig := range map[string]spec.Signature{
		"its own signature": own,
		"the word none":     spec.Signature("none"),
		"another signature": spec.Signature("0xdeadbeef"),
		"an empty one":      {},
		"nil":               nil,
	} {
		for _, st := range []spec.Statement{spec.Statement("s"), spec.Statement("other"), nil} {
			if err := (Signer{}).Verify(st, sig); !errors.Is(err, ErrUnsigned) {
				t.Errorf("Verify(%q, %s) = %v, want ErrUnsigned", st, name, err)
			}
		}
	}
}

// The signature and the key id are the word none, the same each time.
func TestSignatureAndKeyAreTheWordNone(t *testing.T) {
	t.Parallel()
	for range 3 {
		sig, err := Signer{}.Sign(spec.Statement("s"))
		if err != nil || string(sig) != "none" {
			t.Errorf("Sign = %q, %v, want none", sig, err)
		}
		if k := (Signer{}).KeyID(); k != "none" {
			t.Errorf("KeyID = %q, want none", k)
		}
	}
}
