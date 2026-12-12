package redact

import (
	"regexp"
	"strings"
	"testing"

	"github.com/birdtable/go-run/redact/shape"
)

// A-28. A token gitleaks' rules catch is masked through go-run's shape
// rules and skein's own beside them, each by its gitleaks id, the key= of a
// generic key kept; and the rules the wiring hands Use are the ones every
// caller then takes.
//
// It runs alone: it wires its own rules through Use, which every other test
// of the package reads through Shapes, so beside them it handed a parallel
// test's replacer its one rule and that test saw its secrets left in.
//
// What it costs when this fails: a secret reaches the spool, the view or a
// log line, or the mark a reader looks for changes under it.
func TestATokenIsMaskedThroughTheWiredShapes(t *testing.T) { //nolint:paralleltest // serial: it wires the package's rules (Use), which every parallel test reads
	// Built from parts here, so no scanner finds a token in the source.
	x, a36, d10 := strings.Repeat, strings.Repeat("A", 36), strings.Repeat("1", 10)
	for _, c := range []struct{ secret, id string }{
		{"sk-" + "ant-api03-" + x("a", 95), "anthropic-api-key"},
		{"gh" + "p_" + a36, "github-pat"},
		{"gh" + "s_" + a36, "github-app-token"},
		{"gh" + "u_" + a36, "github-app-token"},
		{"gh" + "o_" + a36, "github-oauth"},
		{"gh" + "r_" + a36, "github-refresh-token"},
		{"github" + "_pat_" + x("B", 82), "github-fine-grained-pat"},
		{"AK" + "IA" + x("Q", 16), "aws-access-token"},
		{"xo" + "xb-" + d10 + "-" + d10 + "-" + x("b", 6), "slack-bot-token"},
		{"xo" + "xp-" + d10 + "-" + d10 + "-" + d10 + "-" + x("a", 30), "slack-user-token"},
		{"ey" + "J" + x("a", 20) + ".ey" + "J" + x("b", 20) + "." + x("c", 12), "jwt"},
		{"-----BEGIN " + "RSA PRIVATE KEY-----\nMIIE\n-----END RSA " + "PRIVATE KEY-----", "private-key"},
	} {
		got := Shapes().String("before " + c.secret + " after")
		if got != "before [redacted: "+c.id+"] after" {
			t.Errorf("%s: %q", c.id, got)
		}
	}
	if got := Shapes().String("tok" + "en = " + x("z", 16)); got != "token = [redacted: generic-api-key]" {
		t.Errorf("a generic key keeps its key=: %q", got)
	}
	// The old patterns' width (from review): each of
	// these showed in full under Common alone.
	for _, c := range []struct{ secret, want string }{
		{"xo" + "xa-" + x("a1", 6), "[redacted: slack-token]"},
		{"xo" + "xs-" + x("b2", 6), "[redacted: slack-token]"},
		{"xo" + "xo-" + x("c3", 6), "[redacted: slack-token]"},
		{"xo" + "xr-" + x("d4", 6), "[redacted: slack-token]"},
		{"xo" + "xp-" + x("eF", 8), "[redacted: slack-token]"},
		{"xo" + "xb-" + x("gH", 8), "[redacted: slack-token]"},
		{"pass" + "word=" + x("h", 12), "password=[redacted: assigned-secret-value]"},
		{"au" + "th=" + x("k", 16), "auth=[redacted: assigned-secret-value]"},
		{"api" + "_key: " + x("m", 12), "api_key: [redacted: assigned-secret-value]"},
	} {
		if got := Shapes().String("before " + c.secret + " after"); got != "before "+c.want+" after" {
			t.Errorf("%q: %q", c.secret, got)
		}
	}
	if got := Shapes().String("nothing here"); got != "nothing here" {
		t.Error(got)
	}

	own, err := shape.New(shape.Rule{ID: "acme-token", Pattern: regexp.MustCompile(`acme_[a-z]{8}`)})
	if err != nil {
		t.Fatal(err)
	}
	Use(own)
	t.Cleanup(func() { wired.Store(nil) })
	if got := Shapes().String("a acme_abcdefgh b"); got != "a [redacted: acme-token] b" {
		t.Errorf("the wired rules: %q", got)
	}
}
