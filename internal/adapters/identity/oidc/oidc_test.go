package oidc

import (
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/coreos/go-oidc/v3/oidc/oidctest"

	"github.com/birdtable/skein/internal/kernel/spec"
)

// clientID is the client skein is registered as at the made-up issuer.
const clientID = "skein-test"

// local is the OS user's Identity a test hands in: uid:501, a person.
type local struct{}

func (local) Current() spec.Principal {
	return spec.Principal{ID: "uid:501", Roles: []spec.Role{"person"}}
}

func (local) Roles(p spec.Principal) []spec.Role {
	if p.ID == "uid:501" {
		return []spec.Role{"person"}
	}
	return nil
}

func (local) Verify(spec.Token) (spec.Principal, error) {
	return spec.Principal{}, errors.ErrUnsupported
}

func (local) DeviceSignIn(string) (spec.Token, error) { return "", errors.ErrUnsupported }

// roles gives a signed-in person the role reviewer.
func roles(string) []spec.Role { return []spec.Role{"reviewer"} }

// An issuer is a made-up OpenID Connect provider on loopback: its
// discovery document, its keys, and, where device is set, a device flow
// whose token answer carries idToken's ID token.
type issuer struct {
	srv     *httptest.Server
	key     *rsa.PrivateKey
	device  bool
	idToken func(is *issuer) string
}

// newIssuer serves a made-up provider for the test's life.
func newIssuer(t *testing.T, device bool) *issuer {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	is := &issuer{key: key, device: device, idToken: func(is *issuer) string { return is.sign(t, is.claims(clientID, time.Hour)) }}
	// go-oidc's own test server serves the discovery document and the
	// keys; the device flow's two endpoints are this test's, around it.
	base := &oidctest.Server{PublicKeys: []oidctest.PublicKey{{PublicKey: key.Public(), KeyID: keyID, Algorithm: oidc.RS256}}}
	mux := http.NewServeMux()
	mux.Handle("/", base)
	is.srv = httptest.NewServer(mux)
	t.Cleanup(is.srv.Close)
	base.SetIssuer(is.srv.URL)
	mux.HandleFunc("GET /.well-known/openid-configuration", func(w http.ResponseWriter, r *http.Request) {
		if !is.device {
			base.ServeHTTP(w, r)
			return
		}
		rec := httptest.NewRecorder()
		base.ServeHTTP(rec, r)
		var doc map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &doc); err != nil {
			reply(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		doc["device_authorization_endpoint"] = is.srv.URL + "/device" // oidctest's document names no device flow
		reply(w, http.StatusOK, doc)
	})
	mux.HandleFunc("POST /device", func(w http.ResponseWriter, _ *http.Request) {
		reply(w, http.StatusOK, map[string]any{"device_code": "dc-1", "user_code": "WDJB-MJHT", "verification_uri": is.srv.URL + "/activate", "expires_in": 60, "interval": 1})
	})
	mux.HandleFunc("POST /token", func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil || r.Form.Get("device_code") != "dc-1" || r.Form.Get("client_id") != clientID {
			reply(w, http.StatusBadRequest, map[string]string{"error": "invalid_grant"})
			return
		}
		answer := map[string]any{"access_token": "at-1", "refresh_token": "rt-1", "token_type": "Bearer", "expires_in": 60}
		if id := is.idToken(is); id != "" {
			answer["id_token"] = id
		}
		reply(w, http.StatusOK, answer)
	})
	return is
}

// reply writes v as JSON with status.
func reply(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v) // a test server's reply: a write that fails fails the client's read
}

// claims are an ID token's for alice, to aud, expiring in ttl (past, where
// it is below 0).
func (is *issuer) claims(aud string, ttl time.Duration) map[string]any {
	now := time.Now()
	return map[string]any{"iss": is.srv.URL, "sub": "alice", "aud": aud, "iat": now.Unix(), "exp": now.Add(ttl).Unix()}
}

// sign is claims as an ID token the issuer's key signed.
func (is *issuer) sign(t *testing.T, claims map[string]any) string {
	t.Helper()
	return signWith(t, is.key, claims)
}

// keyID is the issuer's signing key's id.
const keyID = "k1"

// signWith is claims as an ID token key signed under keyID, by go-oidc's
// oidctest.
func signWith(t *testing.T, key *rsa.PrivateKey, claims map[string]any) string {
	t.Helper()
	payload, err := json.Marshal(claims)
	if err != nil {
		t.Fatal(err)
	}
	return oidctest.SignIDToken(key, keyID, oidc.RS256, string(payload))
}

// teller records what DeviceSignIn tells the person.
type teller struct {
	mu   sync.Mutex
	said []string
}

func (tl *teller) tell(format string, a ...any) {
	tl.mu.Lock()
	defer tl.mu.Unlock()
	tl.said = append(tl.said, fmt.Sprintf(format, a...))
}

// Verify takes an ID token the provider signed for skein, unexpired, as its
// subject under its issuer with that ID's roles, and refuses any other.
//
// What it costs when this fails: a forged, expired or borrowed token signs
// someone in as a person the provider never named.
func TestVerifyTakesOnlyAnIDTokenTheProviderSignedForSkein(t *testing.T) {
	t.Parallel()
	is := newIssuer(t, false)
	o := New(map[string]Provider{"acme": {Issuer: is.srv.URL, ClientID: clientID}}, local{}, roles, nil)
	p, err := o.Verify(spec.Token(is.sign(t, is.claims(clientID, time.Hour))))
	if err != nil || p.ID != is.srv.URL+"#alice" || !slices.Equal(p.Roles, []spec.Role{"reviewer"}) {
		t.Fatalf("a good token: %+v, %v", p, err)
	}
	if rs := o.Roles(p); !slices.Equal(rs, []spec.Role{"reviewer"}) {
		t.Errorf("Roles of the signed-in person: %v", rs)
	}
	other, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	foreign := is.claims(clientID, time.Hour)
	foreign["iss"] = "https://issuer.example.com"
	for name, tok := range map[string]string{
		"expired":          is.sign(t, is.claims(clientID, -time.Hour)),
		"another client's": is.sign(t, is.claims("someone-else", time.Hour)),
		"another issuer's": is.sign(t, foreign),
		"another key's":    signWith(t, other, is.claims(clientID, time.Hour)),
		"not a token":      "a-token",
		"empty":            "",
	} {
		if p, err := o.Verify(spec.Token(tok)); err == nil || p.ID != "" {
			t.Errorf("%s: %+v, %v", name, p, err)
		}
	}
	if _, err := New(nil, local{}, roles, nil).Verify("a-token"); !errors.Is(err, ErrNoProvider) {
		t.Errorf("no provider: %v", err)
	}
}

// DeviceSignIn tells the person where to go and the code to type, and
// hands back the ID token the provider sent, which Verify takes. It
// writes nothing to the home folder.
//
// What it costs when this fails: an Engine can't sign in where it has no
// browser, or a token lands in a file skein would then hold (R6).
func TestDeviceSignInTellsTheCodeAndHandsBackTheIDToken(t *testing.T) {
	t.Parallel()
	is := newIssuer(t, true)
	tl := &teller{}
	o := New(map[string]Provider{"acme": {Issuer: is.srv.URL, ClientID: clientID}}, local{}, roles, tl.tell)
	home, err := os.ReadDir(os.Getenv("HOME"))
	if err != nil {
		t.Fatal(err)
	}
	tok, err := o.DeviceSignIn("acme")
	if err != nil {
		t.Fatal(err)
	}
	if len(tl.said) != 1 || !strings.Contains(tl.said[0], is.srv.URL+"/activate") || !strings.Contains(tl.said[0], "WDJB-MJHT") {
		t.Errorf("told %q, want the address and the code", tl.said)
	}
	if p, err := o.Verify(tok); err != nil || p.ID != is.srv.URL+"#alice" {
		t.Errorf("the token handed back: %+v, %v", p, err)
	}
	if strings.Contains(string(tok), "at-1") || strings.Contains(string(tok), "rt-1") {
		t.Errorf("the access or refresh token came back: %q", tok)
	}
	after, err := os.ReadDir(os.Getenv("HOME"))
	if err != nil || len(after) != len(home) {
		t.Errorf("the home folder held %d entries and now %d (%v)", len(home), len(after), err)
	}
}

// A device sign-in is refused, by name, at a provider skein has no entry
// for, at one that offers no device flow, and where the provider's answer
// holds no ID token or one that does not check.
//
// What it costs when this fails: a sign-in reads as done with no person
// behind it, or waits on a provider that can't answer.
func TestDeviceSignInIsRefusedWhereItCanNotFinish(t *testing.T) {
	t.Parallel()
	if _, err := New(map[string]Provider{"acme": {Issuer: "https://issuer.example.com", ClientID: clientID}}, local{}, roles, nil).DeviceSignIn("acem"); !errors.Is(err, ErrNoProvider) || !strings.Contains(err.Error(), "acme") {
		t.Errorf("an unknown provider: %v", err)
	}
	plain := newIssuer(t, false)
	if _, err := New(map[string]Provider{"acme": {Issuer: plain.srv.URL, ClientID: clientID}}, local{}, roles, (&teller{}).tell).DeviceSignIn("acme"); err == nil || !strings.Contains(err.Error(), "no device sign-in") {
		t.Errorf("no device flow: %v", err)
	}
	for name, c := range map[string]struct {
		id   func(*issuer) string
		want string
	}{
		"no ID token":      {func(*issuer) string { return "" }, "sent no ID token"},
		"another client's": {func(is *issuer) string { return is.sign(t, is.claims("someone-else", time.Hour)) }, "does not check"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			is := newIssuer(t, true)
			is.idToken = c.id
			if tok, err := New(map[string]Provider{"acme": {Issuer: is.srv.URL, ClientID: clientID}}, local{}, roles, (&teller{}).tell).DeviceSignIn("acme"); err == nil || tok != "" || !strings.Contains(err.Error(), c.want) {
				t.Errorf("%q, %v, want it refused as %q", tok, err, c.want)
			}
		})
	}
}

// Who runs the process, and anyone not signed in by a provider, is the
// local Identity's, with its roles; nobody holds none.
//
// What it costs when this fails: the OS user on a one-person server is
// asked to sign in, or a signed-in person takes the OS user's roles.
func TestCurrentAndTheLocalRolesAreTheLocalIdentitys(t *testing.T) {
	t.Parallel()
	o := New(map[string]Provider{"acme": {Issuer: "https://issuer.example.com", ClientID: clientID}}, local{}, roles, nil)
	if p := o.Current(); p.ID != "uid:501" || !slices.Equal(o.Roles(p), []spec.Role{"person"}) {
		t.Errorf("Current: %+v, roles %v", p, o.Roles(p))
	}
	if rs := o.Roles(spec.Principal{ID: "https://issuer.example.com#bob"}); !slices.Equal(rs, []spec.Role{"reviewer"}) {
		t.Errorf("a provider's person: %v", rs)
	}
	if rs := o.Roles(spec.Principal{}); rs != nil {
		t.Errorf("nobody: %v", rs)
	}
}
