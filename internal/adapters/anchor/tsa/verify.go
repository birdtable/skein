package tsa

import (
	"bytes"
	"crypto"
	"crypto/x509"

	"github.com/digitorus/timestamp"
)

// verify checks a stored token with the network down (12.7: it recomputes
// a chain offline from the file and the anchors): everything it needs is
// the token, the root it is checked against and the roots a person gave.

// Trust is what Verify found of a token that holds: whether its
// certificate's chain was checked.
type Trust string

// The two results of a token that holds.
const (
	// Trusted is a token whose every certificate chains to the roots given,
	// at the token's time.
	Trusted Trust = "signature valid, chain trusted"
	// ChainNotChecked is a token checked with no roots: its signature holds
	// by the certificate inside it, which nothing has tied to an authority.
	// It is never Trusted.
	ChainNotChecked Trust = "signature valid, chain not checked"
)

// Untrusted is a token whose certificate does not chain to the roots given.
const Untrusted Reason = "untrusted"

// Verify checks token, a stored receipt, against root, the heads log's root
// in hex, and dials nothing. The token must parse with its CMS signature
// holding by the certificate inside it, and its message imprint must be the
// root's Digest, else it fails with "token is for another digest". With
// roots, every certificate in the token must chain to them at the token's
// time, and the result is Trusted; with none, the chain is not checked and
// the result says so. A failure is an *Error with its reason code.
func Verify(token []byte, root string, roots *x509.CertPool) (Trust, error) {
	digest, err := Digest(root)
	if err != nil {
		return "", err
	}
	ts, err := timestamp.Parse(token)
	if err != nil {
		return "", &Error{Reason: Malformed, Detail: "the token does not parse or its signature does not hold", Err: err}
	}
	if ts.HashAlgorithm != crypto.SHA256 || !bytes.Equal(ts.HashedMessage, digest) {
		return "", &Error{Reason: OtherDigest, Detail: "token is for another digest"}
	}
	if len(ts.Certificates) == 0 {
		return "", &Error{Reason: Malformed, Detail: "the token carries no certificate to check its signature by"}
	}
	if roots == nil {
		return ChainNotChecked, nil
	}
	inter := x509.NewCertPool()
	for _, c := range ts.Certificates {
		inter.AddCert(c)
	}
	for _, c := range ts.Certificates {
		opts := x509.VerifyOptions{Roots: roots, Intermediates: inter, CurrentTime: ts.Time, KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageAny}}
		if _, err := c.Verify(opts); err != nil {
			return "", &Error{Reason: Untrusted, Detail: "the token's certificate " + c.Subject.CommonName + " does not chain to the roots", Err: err}
		}
	}
	return Trusted, nil
}
