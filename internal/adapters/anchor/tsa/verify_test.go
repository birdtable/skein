package tsa_test

import (
	"crypto/x509"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/adapters/anchor/tsa"
	"github.com/birdtable/skein/internal/adapters/anchor/tsa/testdata"
	"github.com/birdtable/skein/internal/kernel/spec"
)

// stored is a token the made-up authority stamped for root, as a receipt
// keeps it, and that authority's CA; the authority is gone by the time it
// returns, so whatever checks the token next does it offline.
func stored(t *testing.T) ([]byte, *testdata.CA) {
	t.Helper()
	ca, err := testdata.NewCA()
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(&testdata.Service{CA: ca, Mode: testdata.Grant})
	a, err := tsa.New(tsa.Config{URL: srv.URL, Client: srv.Client()})
	if err != nil {
		t.Fatal(err)
	}
	r, err := a.Anchor(t.Context(), spec.Head{Seq: 7, Hash: root})
	srv.Close()
	if err != nil {
		t.Fatal(err)
	}
	return r.Proof, ca
}

// reason is err's reason code, "" when err is not a *tsa.Error.
func reason(err error) tsa.Reason {
	if e, ok := errors.AsType[*tsa.Error](err); ok {
		return e.Reason
	}
	return ""
}

// A stored token verifies against its root with its authority gone, and
// against any other root it fails with "token is for another digest"; a
// root that is not 32 bytes of hex, and a token whose bytes were changed,
// fail too.
//
// What it costs when this fails: verify ties a head to a token stamped for
// some other root, or needs the authority on the network to say anything.
func TestVerify(t *testing.T) {
	t.Parallel()
	token, ca := stored(t)
	if got, err := tsa.Verify(token, root, ca.Roots); err != nil || got != tsa.Trusted {
		t.Errorf("the token against its root: %q, %v, want %q", got, err, tsa.Trusted)
	}
	other := "0" + root[1:]
	if other == root {
		other = "1" + root[1:]
	}
	if got, err := tsa.Verify(token, other, ca.Roots); err == nil || !strings.Contains(err.Error(), "token is for another digest") || reason(err) != tsa.OtherDigest {
		t.Errorf("the token against another root: %q, %v, want %q", got, err, "token is for another digest")
	}
	if _, err := tsa.Verify(token, "not hex", ca.Roots); reason(err) != tsa.BadRoot {
		t.Errorf("a root that is not hex: %v, want bad-root", err)
	}
	changed := append([]byte(nil), token...)
	changed[len(changed)-3] ^= 0xff
	if got, err := tsa.Verify(changed, root, ca.Roots); err == nil || got != "" {
		t.Errorf("a token with a changed byte: %q, %v, want a failure", got, err)
	}
}

// With no roots a token that holds is "signature valid, chain not checked",
// never trusted; with another authority's roots, or an empty pool, it
// fails, and with its own it is trusted.
//
// What it costs when this fails: a token any key could have signed reads as
// one the team's authority stamped, because nobody gave the roots.
func TestVerifyRoots(t *testing.T) {
	t.Parallel()
	token, ca := stored(t)
	got, err := tsa.Verify(token, root, nil)
	if err != nil || got != tsa.ChainNotChecked || string(got) != "signature valid, chain not checked" {
		t.Errorf("no roots: %q, %v, want %q", got, err, "signature valid, chain not checked")
	}
	stranger, err := testdata.NewCA()
	if err != nil {
		t.Fatal(err)
	}
	for name, roots := range map[string]*x509.CertPool{"another authority's roots": stranger.Roots, "an empty pool": x509.NewCertPool()} {
		if got, err := tsa.Verify(token, root, roots); err == nil || got != "" || reason(err) != tsa.Untrusted {
			t.Errorf("%s: %q, %v, want an untrusted failure", name, got, err)
		}
	}
	if got, err := tsa.Verify(token, root, ca.Roots); err != nil || got != tsa.Trusted {
		t.Errorf("its own roots: %q, %v, want %q", got, err, tsa.Trusted)
	}
}
