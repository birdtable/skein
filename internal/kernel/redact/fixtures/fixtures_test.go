// Package fixtures holds one made-up example of each secret shape the
// engine's redactor and gitleaks take out (#2664), in shapes.json: shapes
// only, no value that is or was a live secret. Tests that need a secret
// read one here; .gitleaks.toml passes the file by its path, and
// internal/tooling/repo's TestGitleaksFindsEachFixtureShape has the pinned
// gitleaks find each one anywhere else.
package fixtures_test

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/birdtable/skein/internal/domain/redact"
)

// A Shape is one fixture: the redactor's rule id it fires, gitleaks' rule id
// for it, and the made-up value.
type Shape struct {
	Rule     string `json:"rule"`
	Gitleaks string `json:"gitleaks"`
	Value    string `json:"value"`
}

func shapes(t *testing.T) []Shape {
	t.Helper()
	b, err := os.ReadFile("shapes.json")
	if err != nil {
		t.Fatal(err)
	}
	var f struct{ Shapes []Shape }
	if err := json.Unmarshal(b, &f); err != nil {
		t.Fatal(err)
	}
	return f.Shapes
}

// Every fixture fires its listed rule id under the engine's redactor, the
// rules the binary wires (domain/redact's Shipped): what
// comes out holds the rule's mark and none of the value past what the rule
// keeps (a key=), and each of the redactor's rules has a fixture. A failure
// names the fixture by its rule, never its value.
//
// What it costs when this fails: a test of the redactor checks a shape no
// rule takes, or a rule has no fixture and a change to it goes unseen.
func TestEachFixtureFiresItsRule(t *testing.T) {
	t.Parallel()
	r, err := redact.New()
	if err != nil {
		t.Fatal(err)
	}
	fixed := map[string]bool{}
	for _, s := range shapes(t) {
		fixed[s.Rule] = true
		got := r.String(s.Value)
		mark := "[redacted: " + s.Rule + "]"
		if !strings.Contains(got, mark) {
			t.Errorf("%s: the redactor did not fire %s on it", s.Rule, s.Rule)
			continue
		}
		if kept, _, _ := strings.Cut(got, mark); !strings.HasPrefix(s.Value, kept) || strings.Contains(got, s.Value) {
			t.Errorf("%s: the redactor left more of the value than its rule keeps", s.Rule)
		}
	}
	for _, rule := range redact.Shipped() {
		if !fixed[rule.ID] {
			t.Errorf("the redactor's rule %s has no fixture in shapes.json", rule.ID)
		}
	}
}
