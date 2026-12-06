package redact

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/birdtable/go-run/redact/shape"
)

// Every fixture shapes.json lists fires its rule under the shipped rules,
// More's seven among them (#2666), leaving no more of its value than the
// rule keeps; and sentences that name a token, a bearer, a password or a
// URL with no secret's shape in them come out as they went in. The values
// are read from the fixtures file, which the secrets scan passes by its
// path, so no scanner finds one here. A failure names the rule, never the
// value.
//
// What it costs when this fails: a Stripe, npm, PyPI, Google or Azure key,
// a bearer header or a database password reaches the spool, the view or a
// log line; or the redactor eats a person's plain words about tokens.
func TestShippedRules(t *testing.T) {
	t.Parallel()
	b, err := os.ReadFile(filepath.Join("..", "..", "kernel", "redact", "fixtures", "shapes.json"))
	if err != nil {
		t.Fatal(err)
	}
	var f struct {
		Shapes []struct{ Rule, Value string }
	}
	if err := json.Unmarshal(b, &f); err != nil {
		t.Fatal(err)
	}
	r, err := New()
	if err != nil {
		t.Fatal(err)
	}
	fixed := map[string]bool{}
	for _, s := range f.Shapes {
		fixed[s.Rule] = true
		got := r.String(s.Value)
		mark := "[redacted: " + s.Rule + "]"
		kept, _, found := strings.Cut(got, mark)
		if !found || !strings.HasPrefix(s.Value, kept) || strings.Contains(got, s.Value) {
			t.Errorf("%s: its fixture did not fire it, or more of the value than the rule keeps is left", s.Rule)
		}
	}
	for _, rule := range More() {
		if !fixed[rule.ID] {
			t.Errorf("More's rule %s has no fixture in shapes.json", rule.ID)
		}
		if !slices.ContainsFunc(Shipped(), func(o shape.Rule) bool { return o.ID == rule.ID }) {
			t.Errorf("More's rule %s is not in Shipped, so nothing ships it", rule.ID)
		}
	}
	for _, decoy := range []string{
		"the token was refreshed before the deploy, so ask for a new token",
		"token: expired",
		"send the bearer token in the header",
		"Authorization: Bearer <token>",
		"the password is in the vault, not here",
		"connect to https://ann:secret@example.com or postgres://db.example.com:5432/acme",
		"git clone https://x-access-token:${READ_TOKEN}@github.com/acme/shop",
	} {
		if got := r.String(decoy); got != decoy {
			t.Errorf("a sentence with no secret's shape came out changed:\n%q\n%q", decoy, got)
		}
	}
}
