package contract

import (
	"bytes"
	"fmt"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// A SignerCase is a Signer and what the suite asks it: two statements that
// differ, and None, the adapter that leaves a bundle unsigned, where the
// adapter has one; nil skips its promise.
type SignerCase struct {
	Signer           spec.Signer
	Statement, Other spec.Statement
	None             spec.Signer
}

// Signer checks spec.Signer, one subtest per promise: a signature verifies
// for the statement it signed; it verifies for no other statement, nor
// altered or empty, and Verify says why; the key id is stable; and the none
// signer's signature never verifies. That Verify reaches no network is a
// promise the suite cannot see from inside the process, so it is the
// adapter's own test to hold.
func Signer(t *testing.T, factory func(*testing.T) SignerCase) {
	t.Helper()
	for _, p := range signerPromises() {
		t.Run(p.name, func(t *testing.T) {
			t.Parallel()
			if faults := p.check(factory(t)); len(faults) > 0 {
				t.Errorf("%d fault(s):\n%s", len(faults), strings.Join(faults, "\n"))
			}
		})
	}
}

type signerPromise struct {
	name  string
	check func(SignerCase) []string
}

// The promises' names, which the faulty adapters' test names too.
const (
	promiseVerifiesItsOwn  = "a signature verifies for the statement it signed"
	promiseVerifiesNoOther = "a signature verifies for no other statement, and says why"
	promiseStableKey       = "its key id is stable"
	promiseNoneIsUnsigned  = "the none signer's signature never verifies"
)

func signerPromises() []signerPromise {
	return []signerPromise{
		{promiseVerifiesItsOwn, verifiesItsOwn},
		{promiseVerifiesNoOther, verifiesNoOther},
		{promiseStableKey, stableKey},
		{promiseNoneIsUnsigned, noneIsUnsigned},
	}
}

func verifiesItsOwn(c SignerCase) []string {
	sig, err := c.Signer.Sign(c.Statement)
	if err != nil {
		return []string{fmt.Sprintf("Sign: %v", err)}
	}
	if err := c.Signer.Verify(c.Statement, sig); err != nil {
		return []string{fmt.Sprintf("Verify of its own signature: %v, want nil", err)}
	}
	return nil
}

func verifiesNoOther(c SignerCase) []string {
	if bytes.Equal(c.Statement, c.Other) {
		return []string{"the case's two statements are the same: the suite needs two that differ"}
	}
	sig, err := c.Signer.Sign(c.Statement)
	if err != nil {
		return []string{fmt.Sprintf("Sign: %v", err)}
	}
	altered := append(spec.Signature(nil), sig...)
	if len(altered) > 0 {
		altered[len(altered)-1] ^= 0xff
	}
	var out []string
	for _, w := range []struct {
		what string
		st   spec.Statement
		sig  spec.Signature
	}{
		{"another statement's", c.Other, sig},
		{"an altered signature", c.Statement, altered},
		{"an empty signature", c.Statement, nil},
	} {
		switch err := c.Signer.Verify(w.st, w.sig); {
		case err == nil:
			out = append(out, fmt.Sprintf("Verify of %s: nil, want an error", w.what))
		case strings.TrimSpace(err.Error()) == "":
			out = append(out, fmt.Sprintf("Verify of %s: an error that says nothing", w.what))
		}
	}
	return out
}

func stableKey(c SignerCase) []string {
	first := c.Signer.KeyID()
	if strings.TrimSpace(first) == "" {
		return []string{"KeyID is empty"}
	}
	if _, err := c.Signer.Sign(c.Statement); err != nil {
		return []string{fmt.Sprintf("Sign: %v", err)}
	}
	for range 2 {
		if k := c.Signer.KeyID(); k != first {
			return []string{fmt.Sprintf("KeyID is %q, then %q", first, k)}
		}
	}
	return nil
}

func noneIsUnsigned(c SignerCase) []string {
	if c.None == nil {
		return nil
	}
	sig, err := c.None.Sign(c.Statement)
	if err != nil {
		return []string{fmt.Sprintf("the none signer's Sign: %v, want a signature value", err)}
	}
	if err := c.None.Verify(c.Statement, sig); err == nil {
		return []string{"the none signer's signature verified, want it reported unsigned"}
	}
	return nil
}
