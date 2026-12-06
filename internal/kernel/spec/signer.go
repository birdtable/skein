package spec

// The Signer slot (D8): signs a statement of the evidence bundle.
// The adapters are the customer's own (a KMS, cosign, a hardware key) and none, which leaves
// the bundle unsigned and says so. Interface only.

// A Statement is the bytes to be signed.
type Statement []byte

// A Signature is what a signer returns for a statement.
type Signature []byte

// A Signer signs statements and checks signatures.
type Signer interface {
	// Sign returns the signature of the statement.
	Sign(statement Statement) (Signature, error)
	// Verify returns nil when the signature is this signer's for the statement.
	Verify(statement Statement, signature Signature) error
	// KeyID names the key that signs.
	KeyID() string
}
