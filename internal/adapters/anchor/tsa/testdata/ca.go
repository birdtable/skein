// Package testdata is a made-up time stamp authority for anchor/tsa's
// tests: a root certificate, a time stamping certificate it signs, and an
// http.Handler that answers RFC 3161 requests as an authority does, or in
// one of the ways one fails. Its keys are made fresh by NewCA and are no
// one's; its service listens on loopback alone, through httptest.
package testdata

import (
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/asn1"
	"io"
	"math/big"
	"net/http"
	"sync"
	"time"

	"github.com/digitorus/timestamp"
)

// CA is a root and the time stamping certificate it signed.
type CA struct {
	Root   *x509.Certificate
	Roots  *x509.CertPool
	Signer *x509.Certificate
	key    crypto.Signer
}

// NewCA makes a root and a time stamping certificate under it, valid from
// a day before now for a year.
func NewCA() (*CA, error) {
	rootKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	from := time.Now().Add(-24 * time.Hour)
	rootTmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "acme test root"},
		NotBefore: from, NotAfter: from.AddDate(1, 0, 0),
		IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign,
	}
	rootDER, err := x509.CreateCertificate(rand.Reader, rootTmpl, rootTmpl, &rootKey.PublicKey, rootKey)
	if err != nil {
		return nil, err
	}
	root, err := x509.ParseCertificate(rootDER)
	if err != nil {
		return nil, err
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(2), Subject: pkix.Name{CommonName: "acme test time stamps"},
		NotBefore: from, NotAfter: from.AddDate(1, 0, 0),
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageTimeStamping},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, root, &key.PublicKey, rootKey)
	if err != nil {
		return nil, err
	}
	signer, err := x509.ParseCertificate(der)
	if err != nil {
		return nil, err
	}
	pool := x509.NewCertPool()
	pool.AddCert(root)
	return &CA{Root: root, Roots: pool, Signer: signer, key: key}, nil
}

// Mode is how a Service answers.
type Mode int

// The ways a Service answers.
const (
	// Grant stamps the request's digest, with its nonce and the certificate.
	Grant Mode = iota
	// Reject answers status 2, rejection, with no token.
	Reject
	// Garbage answers bytes that are no TimeStampResp.
	Garbage
	// Slow answers nothing until the request's context ends.
	Slow
	// ServerError answers HTTP 500.
	ServerError
	// OtherDigest stamps a digest that is not the request's.
	OtherDigest
	// OtherNonce stamps the request's digest with another nonce.
	OtherNonce
)

// policy is the made-up policy the tokens name.
func policy() asn1.ObjectIdentifier { return asn1.ObjectIdentifier{1, 3, 6, 1, 4, 1, 99999, 1} }

// Service answers time stamp requests for its CA, as Mode says.
type Service struct {
	CA   *CA
	Mode Mode

	mu   sync.Mutex
	last *timestamp.Request
}

// Last is the last request the service read, nil before one.
func (s *Service) Last() *timestamp.Request {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.last
}

func (s *Service) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(io.LimitReader(r.Body, 1<<16))
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	req, err := timestamp.ParseRequest(body)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	s.mu.Lock()
	s.last = req
	mode := s.Mode
	s.mu.Unlock()
	var out []byte
	switch mode {
	case Slow:
		<-r.Context().Done()
		return
	case ServerError:
		http.Error(w, "the authority is down", http.StatusInternalServerError)
		return
	case Garbage:
		out = []byte("not a time stamp")
	case Reject:
		out, err = timestamp.CreateErrorResponse(timestamp.Rejection, timestamp.BadDataFormat)
	default:
		out, err = s.grant(req, mode)
	}
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/timestamp-reply")
	if _, err := w.Write(out); err != nil {
		return // the client went away: nothing is left to tell it
	}
}

// grant is a signed answer for req, its digest or nonce changed as mode says.
func (s *Service) grant(req *timestamp.Request, mode Mode) ([]byte, error) {
	digest, nonce := req.HashedMessage, req.Nonce
	if mode == OtherDigest {
		digest = append([]byte(nil), digest...)
		digest[0] ^= 0xff
	}
	if mode == OtherNonce {
		nonce = new(big.Int).Add(nonce, big.NewInt(1))
	}
	ts := timestamp.Timestamp{
		HashAlgorithm: req.HashAlgorithm, HashedMessage: digest, Time: time.Now().UTC(),
		Nonce: nonce, Policy: policy(), AddTSACertificate: req.Certificates,
	}
	return ts.CreateResponseWithOpts(s.CA.Signer, s.CA.key, crypto.SHA256)
}
