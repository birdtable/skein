// Package tsa is the anchor that asks an RFC 3161 time stamp service to
// stamp the heads log's root (12.7, 7.8 anchor/tsa). The authority is the
// team's own, named in [record] anchor: skein ships no URL. The request
// is the sha256 of the root's 32 bytes, with certReq set and a nonce; the
// answer's status, nonce and message imprint are checked before its token
// is kept, and the token is the receipt, as the authority signed it.
//
// The head an Anchor is handed is the heads log's root: Seq its size, Hash
// the root in hex. This is the one package that opens a connection to the
// authority, and Verify opens none: it checks a token from what the token
// holds and the roots the anchor was built with. It holds no credential
// (R6): a time stamp service is asked, never signed in to.
package tsa

import (
	"bytes"
	"context"
	"crypto"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/asn1"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/digitorus/timestamp"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// DefaultTimeout bounds one request when the config names no timeout.
const DefaultTimeout = 30 * time.Second

// maxAnswer is the most of an answer read: a token with its certificate
// chain is a few kilobytes, and a longer answer is not a time stamp.
const maxAnswer = 1 << 20

// Config is what an anchor is built from.
type Config struct {
	// URL is the authority's address, http or https.
	URL string
	// Client makes the request; a client of the anchor's own when nil.
	Client *http.Client
	// Timeout bounds one request, DefaultTimeout when zero.
	Timeout time.Duration
	// Roots are the authority's root certificates, which every certificate
	// in a token must chain to for Verify to pass; nil checks no chain.
	Roots *x509.CertPool
	// Dir is the receipts folder Publish writes under, <state>/anchors.
	Dir string
}

// Anchor is spec.Anchor for one time stamp authority.
type Anchor struct {
	url     string
	host    string
	client  *http.Client
	timeout time.Duration
	roots   *x509.CertPool
	dir     string
}

var _ spec.Anchor = (*Anchor)(nil)

// New is an anchor for c's authority. A URL that is not http or https, or
// names no host, is refused.
func New(c Config) (*Anchor, error) {
	u, err := url.Parse(c.URL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, fmt.Errorf("anchor/tsa: the authority's URL %q is not an http or https address", c.URL)
	}
	a := &Anchor{url: c.URL, host: u.Host, client: c.Client, timeout: c.Timeout, roots: c.Roots, dir: c.Dir}
	if a.timeout <= 0 {
		a.timeout = DefaultTimeout
	}
	if a.client == nil {
		a.client = &http.Client{}
	}
	return a, nil
}

// Reason is why a stamp was not had: one of the codes below.
type Reason string

// The reasons a stamp fails.
const (
	// Unreachable is a request that got no answer.
	Unreachable Reason = "unreachable"
	// Slow is an answer that did not come within the timeout.
	Slow Reason = "slow"
	// HTTPStatus is an answer whose HTTP status is not 200.
	HTTPStatus Reason = "http-status"
	// Refused is an answer whose PKIStatus grants nothing.
	Refused Reason = "refused"
	// Malformed is an answer that is not a signed token for the request.
	Malformed Reason = "malformed"
	// OtherDigest is a token whose message imprint is not the request's.
	OtherDigest Reason = "other-digest"
	// BadRoot is a root that is not 32 bytes of hex: nothing is asked.
	BadRoot Reason = "bad-root"
)

// Error is a stamp that failed, with its reason code.
type Error struct {
	Reason Reason
	Detail string
	Err    error
}

func (e *Error) Error() string {
	s := "anchor/tsa: " + string(e.Reason) + ": " + e.Detail
	if e.Err != nil {
		s += ": " + e.Err.Error()
	}
	return s
}

func (e *Error) Unwrap() error { return e.Err }

// Status names an answer's PKIStatus (RFC 3161 2.4.2).
type Status int

// The PKIStatus values.
const (
	Granted          Status = 0
	GrantedWithMods  Status = 1
	Rejection        Status = 2
	Waiting          Status = 3
	RevocationNear   Status = 4
	RevocationNotice Status = 5
)

// grants is whether an answer with status s holds a token.
func grants(s Status) bool { return s == Granted || s == GrantedWithMods }

// answer is TimeStampResp, read here so the status is this package's to judge.
type answer struct {
	Status struct {
		Status       Status
		StatusString []string       `asn1:"optional,utf8"`
		FailInfo     asn1.BitString `asn1:"optional"`
	}
	Token asn1.RawValue `asn1:"optional"`
}

// Digest is what the authority is asked to stamp for root: the sha256 of
// the root's 32 bytes, decoded from its hex. That is the digest a person
// holding the root computes to check a token with an outside RFC 3161
// verifier (openssl ts -verify -digest), so a token for the hex text would
// fail there. A root that does not decode to 32 bytes is an *Error with
// the reason bad-root.
func Digest(root string) ([]byte, error) {
	b, err := hex.DecodeString(root)
	if err != nil || len(b) != sha256.Size {
		return nil, &Error{Reason: BadRoot, Detail: fmt.Sprintf("the root %q is not 32 bytes of hex", root), Err: err}
	}
	sum := sha256.Sum256(b)
	return sum[:], nil
}

// Anchor asks the authority to stamp head, the heads log's root, and
// returns its token as the receipt.
func (a *Anchor) Anchor(ctx context.Context, head spec.Head) (spec.Receipt, error) {
	ts, err := a.stamp(ctx, head.Hash)
	if err != nil {
		return spec.Receipt{}, err
	}
	return spec.Receipt{Head: head, Anchor: a.Name(), At: ts.Time, Proof: ts.RawToken}, nil
}

// Name is the anchor as a receipt names it: tsa and the authority's host.
func (a *Anchor) Name() string { return "tsa " + a.host }

// stamp asks for a token over root's digest and checks the answer: a 200,
// a status that grants, a token whose signature holds, with a certificate,
// the request's nonce and the request's imprint.
func (a *Anchor) stamp(ctx context.Context, root string) (*timestamp.Timestamp, error) {
	digest, err := Digest(root)
	if err != nil {
		return nil, err
	}
	nonce, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 64))
	if err != nil {
		return nil, err
	}
	req, err := (&timestamp.Request{HashAlgorithm: crypto.SHA256, HashedMessage: digest, Certificates: true, Nonce: nonce}).Marshal()
	if err != nil {
		return nil, err
	}
	body, err := a.post(ctx, req)
	if err != nil {
		return nil, err
	}
	var ans answer
	rest, err := asn1.Unmarshal(body, &ans)
	if err != nil || len(rest) > 0 {
		return nil, &Error{Reason: Malformed, Detail: "the answer is not a TimeStampResp", Err: err}
	}
	if !grants(ans.Status.Status) {
		return nil, &Error{Reason: Refused, Detail: fmt.Sprintf("status %d %s", ans.Status.Status, strings.Join(ans.Status.StatusString, "; "))}
	}
	ts, err := timestamp.Parse(ans.Token.FullBytes)
	if err != nil {
		return nil, &Error{Reason: Malformed, Detail: "the token does not parse or its signature does not hold", Err: err}
	}
	switch {
	case len(ts.Certificates) == 0:
		return nil, &Error{Reason: Malformed, Detail: "the token carries no certificate, though one was asked for"}
	case ts.Nonce == nil || ts.Nonce.Cmp(nonce) != 0:
		return nil, &Error{Reason: Malformed, Detail: "the token's nonce is not the request's"}
	case ts.HashAlgorithm != crypto.SHA256 || !bytes.Equal(ts.HashedMessage, digest):
		return nil, &Error{Reason: OtherDigest, Detail: "the token stamps another digest than the root's"}
	}
	return ts, nil
}

// post sends req and reads the answer, within the anchor's timeout.
func (a *Anchor) post(ctx context.Context, req []byte) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, a.timeout)
	defer cancel()
	hr, err := http.NewRequestWithContext(ctx, http.MethodPost, a.url, bytes.NewReader(req))
	if err != nil {
		return nil, err
	}
	hr.Header.Set("Content-Type", "application/timestamp-query")
	hr.Header.Set("Accept", "application/timestamp-reply")
	resp, err := a.client.Do(hr)
	if err != nil {
		return nil, a.failed(ctx, "the authority did not answer", err)
	}
	defer resp.Body.Close() //nolint:errcheck // read only: a close loses nothing
	if resp.StatusCode != http.StatusOK {
		return nil, &Error{Reason: HTTPStatus, Detail: fmt.Sprintf("the authority answered %s", resp.Status)}
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxAnswer+1))
	if err != nil {
		return nil, a.failed(ctx, "the answer was cut off", err)
	}
	if len(body) > maxAnswer {
		return nil, &Error{Reason: Malformed, Detail: fmt.Sprintf("the answer is longer than %d bytes", maxAnswer)}
	}
	return body, nil
}

// failed is a transport error's reason: slow when the timeout ended it.
func (a *Anchor) failed(ctx context.Context, detail string, err error) error {
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return &Error{Reason: Slow, Detail: fmt.Sprintf("no answer within %s", a.timeout), Err: err}
	}
	return &Error{Reason: Unreachable, Detail: detail, Err: err}
}

// Verify is nil when r is a token for head from this anchor's authority:
// the receipt names head and the token passes the package's Verify against
// head's root with the anchor's roots, where a chain not checked for want
// of roots is no failure. It dials nothing.
func (a *Anchor) Verify(_ context.Context, head spec.Head, r spec.Receipt) error {
	if r.Head != head {
		return fmt.Errorf("anchor/tsa: the receipt is for %d %s, not %d %s", r.Head.Seq, r.Head.Hash, head.Seq, head.Hash)
	}
	_, err := Verify(r.Proof, head.Hash, a.roots)
	return err
}
