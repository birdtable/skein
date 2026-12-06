// Package none is the Signer that signs nothing and says so (D8): a person with no signer exports a bundle that reads as unsigned,
// never one with an empty field that looks signed.
package none

import (
	"errors"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// ErrUnsigned is what Verify returns for every signature, the none
// signer's own included: a caller tells "unsigned" from a bad signature with
// errors.Is, and can never read it as success.
var ErrUnsigned = errors.New("unsigned: no signer is set")

// Word is both the signature Sign returns and the key id: the bundle carries
// the word none where a signature would be.
const Word = "none"

// Signer signs nothing. It is a value with no state.
type Signer struct{}

// Signer is a spec.Signer (R8).
var _ spec.Signer = Signer{}

// Sign returns the signature none for any statement, and never fails.
func (Signer) Sign(spec.Statement) (spec.Signature, error) {
	return spec.Signature(Word), nil
}

// Verify returns ErrUnsigned for every statement and every signature: the
// none signer vouches for nothing, so no signature is valid.
func (Signer) Verify(spec.Statement, spec.Signature) error {
	return ErrUnsigned
}

// KeyID is the word none, the same on every call.
func (Signer) KeyID() string { return Word }
