package tsa_test

import (
	"bytes"
	"crypto"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/digitorus/timestamp"

	"github.com/birdtable/skein/internal/adapters/anchor/tsa"
	"github.com/birdtable/skein/internal/adapters/anchor/tsa/testdata"
	"github.com/birdtable/skein/internal/kernel/spec"
	"github.com/birdtable/skein/internal/kernel/spec/contract"
	"github.com/birdtable/skein/internal/tooling/isolate"
)

// The heads log's root and the machine's chain head under it, made up.
const (
	root     = "5d41402abc4b2a76b9719d911017c592ae2c3d4e5f60718293a4b5c6d7e8f901"
	headHash = "9f2c4e1a7b3d5f60819a2b3c4d5e6f708192a3b4c5d6e7f8091a2b3c4d5e6f70"
)

// authority is a made-up authority on loopback in mode, and an anchor for
// it that keeps receipts under a folder of the test's own.
func authority(t *testing.T, mode testdata.Mode, timeout time.Duration) (*tsa.Anchor, *testdata.Service, string) {
	t.Helper()
	ca, err := testdata.NewCA()
	if err != nil {
		t.Fatal(err)
	}
	svc := &testdata.Service{CA: ca, Mode: mode}
	srv := httptest.NewServer(svc)
	t.Cleanup(srv.Close)
	dir := isolate.TempDir(t)
	a, err := tsa.New(tsa.Config{URL: srv.URL, Client: srv.Client(), Timeout: timeout, Roots: ca.Roots, Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	return a, svc, dir
}

func publication() tsa.Publication {
	return tsa.Publication{Machine: "box", Head: spec.Head{Seq: 41, Hash: headHash}, Root: spec.Head{Seq: 7, Hash: root}}
}

// Against a made-up authority that signs with a test CA, a root is
// stamped: the request is the sha256 of the root's 32 bytes with certReq
// set, and the token is kept beside its manifest, which names the machine,
// its head, the root, the authority and the token's digest. The kept token
// stamps the root's digest, carries its certificate and verifies.
//
// What it costs when this fails: a receipt is kept for something other
// than the root, so verify can never tie a head to it.
func TestPublish(t *testing.T) {
	t.Parallel()
	a, svc, dir := authority(t, testdata.Grant, 0)
	m, err := a.Publish(t.Context(), publication())
	if err != nil {
		t.Fatal(err)
	}
	b, err := hex.DecodeString(root)
	if err != nil {
		t.Fatal(err)
	}
	want := sha256.Sum256(b)
	if req := svc.Last(); req == nil || req.HashAlgorithm != crypto.SHA256 || !bytes.Equal(req.HashedMessage, want[:]) || !req.Certificates || req.Nonce == nil {
		t.Errorf("the request: %+v", req)
	}
	token, err := os.ReadFile(filepath.Join(dir, "box", m.Receipt))
	if err != nil {
		t.Fatal(err)
	}
	ts, err := timestamp.Parse(token)
	if err != nil {
		t.Fatal(err)
	}
	if ts.HashAlgorithm != crypto.SHA256 || !bytes.Equal(ts.HashedMessage, want[:]) {
		t.Errorf("the kept token stamps %x, not the root's digest %x", ts.HashedMessage, want)
	}
	if len(ts.Certificates) == 0 {
		t.Error("the kept token carries no certificate")
	}
	raw, err := os.ReadFile(filepath.Join(dir, "box", m.Receipt[:len(m.Receipt)-len(".tsr")]+".json"))
	if err != nil {
		t.Fatal(err)
	}
	var kept tsa.Manifest
	if err := json.Unmarshal(raw, &kept); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(token)
	if kept != m || kept.Machine != "box" || kept.Seq != 41 || kept.Hash != headHash || kept.Size != 7 || kept.Root != root ||
		kept.Kind != "tsa" || kept.TokenSHA256 != hex.EncodeToString(sum[:]) || !kept.AnchoredAt.Equal(ts.Time) {
		t.Errorf("the manifest: %+v, returned %+v", kept, m)
	}
	r := spec.Receipt{Head: spec.Head{Seq: 7, Hash: root}, Anchor: a.Name(), At: ts.Time, Proof: token}
	if err := a.Verify(t.Context(), r.Head, r); err != nil {
		t.Errorf("the kept token does not verify against its root: %v", err)
	}
}

// A refused, malformed, slow or otherwise wrong answer is an *tsa.Error
// with its reason code, and Publish keeps no file for it.
//
// What it costs when this fails: a rejection or a token for another
// digest is kept as a receipt, and verify trusts a root no one stamped.
func TestPublishFailures(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name string
		mode testdata.Mode
		want tsa.Reason
	}{
		{"refused", testdata.Reject, tsa.Refused},
		{"malformed", testdata.Garbage, tsa.Malformed},
		{"slow", testdata.Slow, tsa.Slow},
		{"server error", testdata.ServerError, tsa.HTTPStatus},
		{"another digest", testdata.OtherDigest, tsa.OtherDigest},
		{"another nonce", testdata.OtherNonce, tsa.Malformed},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			a, _, dir := authority(t, c.mode, 300*time.Millisecond)
			_, err := a.Publish(t.Context(), publication())
			var e *tsa.Error
			if !errors.As(err, &e) || e.Reason != c.want {
				t.Fatalf("%v, want the reason %s", err, c.want)
			}
			noFiles(t, dir)
		})
	}
	t.Run("a root that is not 32 bytes", func(t *testing.T) {
		t.Parallel()
		a, svc, dir := authority(t, testdata.Grant, 0)
		for _, bad := range []string{"", root[:63], root[:62], root + "00", "zz" + root[2:]} {
			p := publication()
			p.Root.Hash = bad
			_, err := a.Publish(t.Context(), p)
			var e *tsa.Error
			if !errors.As(err, &e) || e.Reason != tsa.BadRoot {
				t.Errorf("the root %q: %v, want the reason bad-root", bad, err)
			}
		}
		if svc.Last() != nil {
			t.Error("a bad root was sent to the authority")
		}
		noFiles(t, dir)
	})
	t.Run("unreachable", func(t *testing.T) {
		t.Parallel()
		srv := httptest.NewServer(&testdata.Service{})
		url := srv.URL
		srv.Close()
		dir := isolate.TempDir(t)
		a, err := tsa.New(tsa.Config{URL: url, Dir: dir})
		if err != nil {
			t.Fatal(err)
		}
		_, err = a.Publish(t.Context(), publication())
		var e *tsa.Error
		if !errors.As(err, &e) || e.Reason != tsa.Unreachable {
			t.Fatalf("%v, want the reason unreachable", err)
		}
		noFiles(t, dir)
	})
}

// noFiles fails when anything was written under dir.
func noFiles(t *testing.T, dir string) {
	t.Helper()
	_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			t.Errorf("a failed stamp left %s", p)
		}
		return nil
	})
}

// A URL that is no http or https address is refused before any request.
func TestNewRefusesANonHTTPURL(t *testing.T) {
	t.Parallel()
	for _, u := range []string{"", "file:///etc/passwd", "tsa.example.com", "https://"} {
		if _, err := tsa.New(tsa.Config{URL: u}); err == nil {
			t.Errorf("%q was taken", u)
		}
	}
}

// anchor/tsa keeps spec.Anchor's promises against a made-up authority.
func TestTheAnchorContract(t *testing.T) {
	t.Parallel()
	contract.Anchor(t, func(t *testing.T) contract.AnchorCase {
		t.Helper()
		a, _, _ := authority(t, testdata.Grant, 0)
		return contract.AnchorCase{Anchor: a}
	})
}
