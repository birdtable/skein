package contract

import (
	"crypto/hmac"
	"crypto/sha256"
	"errors"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// signerKeyed is a signer with a made-up key: an HMAC of the statement.
type signerKeyed struct{ key []byte }

func (k signerKeyed) Sign(s spec.Statement) (spec.Signature, error) {
	m := hmac.New(sha256.New, k.key)
	m.Write(s)
	return m.Sum(nil), nil
}

func (k signerKeyed) Verify(s spec.Statement, sig spec.Signature) error {
	want, _ := k.Sign(s)
	if !hmac.Equal(want, sig) {
		return errors.New("the signature is not this key's for the statement")
	}
	return nil
}

func (signerKeyed) KeyID() string { return "made-up-key-1" }

// none leaves a statement unsigned and says so.
type none struct{}

func (none) Sign(spec.Statement) (spec.Signature, error) { return spec.Signature("unsigned"), nil }
func (none) Verify(spec.Statement, spec.Signature) error {
	return errors.New("unsigned: no signer is set")
}
func (none) KeyID() string { return "none" }

func signerCase(*testing.T) SignerCase {
	return SignerCase{
		Signer:    signerKeyed{key: []byte("a made-up key, not a secret")},
		Statement: spec.Statement(`{"tree":"t-1","verdict":"pass"}`),
		Other:     spec.Statement(`{"tree":"t-1","verdict":"fail"}`),
		None:      none{},
	}
}

// The suite every Signer is held to, run against a made-up keyed signer and
// the none signer.
//
// What it costs when this fails: each signer adapter decides on its own
// what a signature proves, and an evidence bundle reads as signed when
// nothing signed it.
func TestSignerContract(t *testing.T) {
	t.Parallel()
	Signer(t, signerCase)
}

// verifiesAnything says yes to every signature.
type verifiesAnything struct{ signerKeyed }

func (verifiesAnything) Verify(spec.Statement, spec.Signature) error { return nil }

// silent refuses with an error that says nothing.
type silent struct{ signerKeyed }

func (s silent) Verify(st spec.Statement, sig spec.Signature) error {
	if s.signerKeyed.Verify(st, sig) != nil {
		return errors.New(" ")
	}
	return nil
}

// rotates names another key each time it is asked.
type rotates struct {
	signerKeyed
	n *int
}

func (r rotates) KeyID() string { *r.n++; return "key-" + string(rune('a'+*r.n)) }

// noneVerifies takes its own placeholder for a signature.
type noneVerifies struct{ none }

func (noneVerifies) Verify(spec.Statement, spec.Signature) error { return nil }

// The suite fails the adapters it exists to catch: each fault below fails
// the promise named.
//
// What it costs when this fails: the suite passes a Signer that verifies
// anything, and holds nothing.
func TestSignerFailsTheFaultyAdapter(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name    string
		wrap    func(SignerCase) SignerCase
		promise string
	}{
		{"a signer that verifies anything", func(c SignerCase) SignerCase {
			c.Signer = verifiesAnything{c.Signer.(signerKeyed)}
			return c
		}, promiseVerifiesNoOther},
		{"a refusal that says nothing", func(c SignerCase) SignerCase {
			c.Signer = silent{c.Signer.(signerKeyed)}
			return c
		}, promiseVerifiesNoOther},
		{"a key id that changes", func(c SignerCase) SignerCase {
			c.Signer = rotates{c.Signer.(signerKeyed), new(int)}
			return c
		}, promiseStableKey},
		{"a none signer whose signature verifies", func(c SignerCase) SignerCase {
			c.None = noneVerifies{}
			return c
		}, promiseNoneIsUnsigned},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			c := tc.wrap(signerCase(t))
			for _, p := range signerPromises() {
				if p.name == tc.promise && len(p.check(c)) == 0 {
					t.Errorf("promise %q passed a faulty adapter", p.name)
				}
			}
		})
	}
}
